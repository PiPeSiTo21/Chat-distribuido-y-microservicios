// Proxy inverso del API Gateway: enruta por prefijo y balancea entre las
// réplicas sanas que Consul reporta (round robin del lado del cliente).
package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"unichat/interno/consul"
	"unichat/interno/web"
)

// Ruta asocia un prefijo público con un servicio de Consul.
type Ruta struct {
	Prefijo  string
	Servicio string
}

type ruta struct {
	prefijo     string
	balanceador *consul.Balanceador
}

// Gateway reparte el tráfico entre las réplicas.
type Gateway struct {
	id         string
	quitar     string
	rutas      []ruta
	cliente    *http.Client
	transporte *http.Transport
	proxies    sync.Map
}

// NuevoGateway crea el gateway. quitar es el prefijo que se elimina al reenviar
// (/api/usuarios/ana → /usuarios/ana). /ws no lleva ese prefijo y se conserva.
func NuevoGateway(id string, cli *consul.Cliente, quitar string, rutas []Ruta) *Gateway {
	g := &Gateway{
		id:     id,
		quitar: quitar,
		cliente: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		transporte: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConns:        200,
			MaxIdleConnsPerHost: 50,
			IdleConnTimeout:     90 * time.Second,
		},
	}
	for _, r := range rutas {
		g.rutas = append(g.rutas, ruta{
			prefijo:     strings.TrimRight(r.Prefijo, "/"),
			balanceador: consul.NuevoBalanceador(cli, r.Servicio),
		})
	}
	return g
}

// Iniciar observa Consul para cada servicio enrutado.
func (g *Gateway) Iniciar(ctx context.Context) {
	for _, r := range g.rutas {
		go r.balanceador.Observar(ctx)
	}
}

// ServeHTTP elige la ruta y la réplica. En HTTP reintenta una vez si la
// réplica no acepta la conexión, para seguir atendiendo cuando una cae.
// El WebSocket se abre una sola vez: la conversación vive en Redis.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(web.HeaderGateway, g.id)
	rt := g.buscar(r.URL.Path)
	if rt == nil {
		web.Error(w, http.StatusNotFound, "ruta no definida en el gateway")
		return
	}
	if esWebsocket(r) {
		g.websocket(w, r, rt)
		return
	}
	g.conReintento(w, r, rt)
}

func (g *Gateway) buscar(rutaPeticion string) *ruta {
	var mejor *ruta
	for i := range g.rutas {
		p := g.rutas[i].prefijo
		if rutaPeticion == p || strings.HasPrefix(rutaPeticion, p+"/") {
			if mejor == nil || len(p) > len(mejor.prefijo) {
				mejor = &g.rutas[i]
			}
		}
	}
	return mejor
}

func (g *Gateway) conReintento(w http.ResponseWriter, r *http.Request, rt *ruta) {
	cuerpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		web.Error(w, http.StatusBadRequest, "no se pudo leer el cuerpo")
		return
	}
	var ultimo error
	visto := map[string]bool{}
	for intento := 1; intento <= 2; intento++ {
		dest, err := rt.balanceador.Siguiente()
		if err != nil {
			ultimo = err
			time.Sleep(150 * time.Millisecond)
			continue
		}
		// Si la primera réplica falló, la siguiente vuelta del round robin
		// puede devolverla otra vez: se salta para probar con otra.
		if visto[dest.ID] && intento > 1 {
			if otra, err := rt.balanceador.Siguiente(); err == nil && !visto[otra.ID] {
				dest = otra
			}
		}
		resp, err := g.reenviar(r, dest, cuerpo)
		if err != nil {
			visto[dest.ID] = true
			ultimo = err
			log.Printf("reenvío a %s falló (intento %d): %v", dest.ID, intento, err)
			continue
		}
		copiarRespuesta(w, resp, g.id)
		return
	}
	msg := "no hay réplicas disponibles"
	if ultimo != nil {
		msg = ultimo.Error()
	}
	web.Error(w, http.StatusBadGateway, msg)
}

func (g *Gateway) reenviar(r *http.Request, dest consul.Instancia, cuerpo []byte) (*http.Response, error) {
	destino := dest.URL + quitarPrefijo(r.URL.Path, g.quitar)
	if r.URL.RawQuery != "" {
		destino += "?" + r.URL.RawQuery
	}
	var body io.Reader
	if len(cuerpo) > 0 {
		body = bytes.NewReader(cuerpo)
	}
	ctx, cancelar := context.WithTimeout(r.Context(), 12*time.Second)
	req, err := http.NewRequestWithContext(ctx, r.Method, destino, body)
	if err != nil {
		cancelar()
		return nil, err
	}
	copiarCabeceras(req.Header, r.Header)
	req.Header.Set(web.HeaderGateway, g.id)
	req.Host = req.URL.Host
	resp, err := g.cliente.Do(req)
	if err != nil {
		cancelar()
		return nil, err
	}
	// El cuerpo se lee en copiarRespuesta; el contexto debe vivir hasta entonces.
	resp.Body = &cuerpoConCancel{ReadCloser: resp.Body, cancelar: cancelar}
	return resp, nil
}

type cuerpoConCancel struct {
	io.ReadCloser
	cancelar context.CancelFunc
}

func (c *cuerpoConCancel) Close() error {
	err := c.ReadCloser.Close()
	c.cancelar()
	return err
}

func (g *Gateway) websocket(w http.ResponseWriter, r *http.Request, rt *ruta) {
	dest, err := rt.balanceador.Siguiente()
	if err != nil {
		web.Error(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	log.Printf("[WS] %s → %s %s", g.id, dest.ID, r.URL.RequestURI())
	g.proxy(dest).ServeHTTP(w, r)
}

func (g *Gateway) proxy(dest consul.Instancia) *httputil.ReverseProxy {
	if p, ok := g.proxies.Load(dest.URL); ok {
		return p.(*httputil.ReverseProxy)
	}
	objetivo, _ := url.Parse(dest.URL)
	p := &httputil.ReverseProxy{
		Transport: g.transporte,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(objetivo)
			pr.Out.URL.Path = quitarPrefijo(pr.In.URL.Path, g.quitar)
			pr.Out.URL.RawPath = ""
			pr.SetXForwarded()
			pr.Out.Header.Set(web.HeaderGateway, g.id)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("websocket hacia %s falló: %v", dest.ID, err)
			web.Error(w, http.StatusBadGateway, "la instancia de chat no aceptó la conexión")
		},
	}
	actual, _ := g.proxies.LoadOrStore(dest.URL, p)
	return actual.(*httputil.ReverseProxy)
}

// Estado lista las réplicas sanas que ve este gateway.
func (g *Gateway) Estado() map[string][]consul.Instancia {
	estado := make(map[string][]consul.Instancia, len(g.rutas))
	for _, r := range g.rutas {
		estado[r.balanceador.Servicio()] = r.balanceador.Instancias()
	}
	return estado
}

func quitarPrefijo(ruta, quitar string) string {
	if quitar != "" && (ruta == quitar || strings.HasPrefix(ruta, quitar+"/")) {
		ruta = strings.TrimPrefix(ruta, quitar)
	}
	if ruta == "" {
		return "/"
	}
	if !strings.HasPrefix(ruta, "/") {
		return "/" + ruta
	}
	return ruta
}

func esWebsocket(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Upgrade")), "websocket") ||
		r.URL.Path == "/ws" || strings.HasPrefix(r.URL.Path, "/ws/")
}

func copiarRespuesta(w http.ResponseWriter, resp *http.Response, gateway string) {
	defer resp.Body.Close()
	copiarCabeceras(w.Header(), resp.Header)
	w.Header().Set(web.HeaderGateway, gateway)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func copiarCabeceras(dst, src http.Header) {
	for k, vals := range src {
		if esHop(k) {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func esHop(k string) bool {
	switch strings.ToLower(k) {
	case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
		"te", "trailer", "trailers", "transfer-encoding", "upgrade":
		return true
	default:
		return false
	}
}

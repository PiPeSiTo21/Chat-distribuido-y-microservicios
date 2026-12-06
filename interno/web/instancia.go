package web

import (
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

// Instancia agrupa la identidad de una réplica.
// El ID es el hostname del contenedor (gateway-1, chat-2, usuarios-1, ...).
type Instancia struct {
	ID        string
	Servicio  string
	Inicio    time.Time
	atendidas atomic.Uint64
}

// NuevaInstancia crea la identidad de esta réplica.
func NuevaInstancia(servicio string) *Instancia {
	id := os.Getenv("INSTANCE_ID")
	if id == "" {
		h, err := os.Hostname()
		if err != nil {
			h = "desconocida"
		}
		id = h
	}
	return &Instancia{ID: id, Servicio: servicio, Inicio: time.Now()}
}

// IPLocal devuelve la dirección que se registra en Consul.
func IPLocal() string {
	if ip := os.Getenv("ADVERTISE_ADDR"); ip != "" {
		return ip
	}
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() && ipnet.IP.To4() != nil {
				return ipnet.IP.String()
			}
		}
	}
	return "127.0.0.1"
}

// Registrar agrega /health e /info al mux.
func (i *Instancia) Registrar(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"estado": "ok", "instancia": i.ID})
	})
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, r *http.Request) {
		JSON(w, http.StatusOK, map[string]any{
			"servicio":             i.Servicio,
			"instancia":            i.ID,
			"ip":                   IPLocal(),
			"activa_desde":         i.Inicio.Format(time.RFC3339),
			"peticiones_atendidas": i.atendidas.Load(),
		})
	})
}

// Middleware agrega X-Instance y cuenta las peticiones (excepto /health).
func (i *Instancia) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(HeaderInstancia, i.ID)
		if r.URL.Path != "/health" {
			i.atendidas.Add(1)
		}
		next.ServeHTTP(w, r)
	})
}

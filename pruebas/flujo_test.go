package pruebas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

func TestFlujo(t *testing.T) {
	if os.Getenv("INTEGRACION") == "" {
		t.Skip("define INTEGRACION=1 para correr contra docker compose")
	}
	base := getenv("BASE_URL", "http://haproxy:8080")
	ctx, cancelar := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancelar()

	sufijo := fmt.Sprintf("%x", time.Now().UnixNano())
	ana := "a" + sufijo[len(sufijo)-8:]
	luis := "l" + sufijo[len(sufijo)-8:]

	anaCreada := postJSON(t, base+"/api/usuarios", map[string]string{"nombre": ana}, http.StatusCreated)
	if anaCreada["nombre"] != ana {
		t.Fatalf("nombre canónico = %v", anaCreada["nombre"])
	}
	postJSON(t, base+"/api/usuarios", map[string]string{"nombre": strings.ToUpper(ana)}, http.StatusConflict)
	postJSON(t, base+"/api/usuarios", map[string]string{"nombre": luis}, http.StatusCreated)

	vistas := map[string]struct{}{}
	for i := 0; i < 8; i++ {
		res, data := getJSON(t, base+"/api/usuarios/instancia")
		vistas[fmt.Sprint(data["instancia"])+"@"+res.Header.Get("X-Gateway")] = struct{}{}
	}
	replicas := map[string]struct{}{}
	for clave := range vistas {
		replicas[strings.Split(clave, "@")[0]] = struct{}{}
	}
	if len(replicas) < 2 {
		t.Fatalf("se esperaban 2 réplicas de ms-usuarios, se vio %v", vistas)
	}

	sala := postJSON(t, base+"/api/salas", map[string]string{"nombre": "Sala " + sufijo[len(sufijo)-6:], "creador": ana}, http.StatusCreated)
	salaID := int64(sala["id"].(float64))
	postJSON(t, base+fmt.Sprintf("/api/salas/%d/miembros", salaID), map[string]string{"usuario": luis}, http.StatusOK)

	var connAna, connLuis *websocket.Conn
	defer func() {
		if connAna != nil {
			connAna.Close()
		}
		if connLuis != nil {
			connLuis.Close()
		}
	}()
	connAna, instAna := abrirChat(t, base, ana)
	connLuis, instLuis := abrirChat(t, base, luis)
	for intento := 0; instAna == instLuis && intento < 8; intento++ {
		connLuis.Close()
		time.Sleep(200 * time.Millisecond)
		connLuis, instLuis = abrirChat(t, base, luis)
	}
	if instAna == instLuis {
		t.Fatal("las dos conexiones cayeron en la misma instancia de chat")
	}
	t.Logf("ana en %s, luis en %s", instAna, instLuis)

	if err := connAna.WriteJSON(map[string]any{"tipo": "unirse", "salaId": salaID}); err != nil {
		t.Fatal(err)
	}
	if err := connLuis.WriteJSON(map[string]any{"tipo": "unirse", "salaId": salaID}); err != nil {
		t.Fatal(err)
	}
	esperarTipo(t, connAna, "unido")
	esperarTipo(t, connLuis, "unido")

	texto := "hola desde " + instAna
	if err := connAna.WriteJSON(map[string]any{"tipo": "mensaje", "salaId": salaID, "texto": texto}); err != nil {
		t.Fatal(err)
	}
	recibido := esperarMensaje(t, connLuis, texto)
	if recibido["instancia"] != instAna {
		t.Fatalf("el mensaje debío salir de %s y llegó marcado como %v", instAna, recibido["instancia"])
	}

	rdb := redis.NewClient(&redis.Options{Addr: getenv("REDIS_ADDR", "redis:6379")})
	defer rdb.Close()
	ttl, err := rdb.TTL(ctx, "presence:"+ana).Result()
	if err != nil {
		t.Fatal(err)
	}
	if ttl <= 0 || ttl > 30*time.Second {
		t.Fatalf("TTL de presence:%s = %s", ana, ttl)
	}
	if err := connAna.WriteJSON(map[string]any{"tipo": "escribiendo", "salaId": salaID}); err != nil {
		t.Fatal(err)
	}
	esperar(t, 3*time.Second, func() bool {
		valor, err := rdb.TTL(ctx, fmt.Sprintf("typing:%d:%s", salaID, ana)).Result()
		return err == nil && valor > 0 && valor <= 3*time.Second
	})

	var eventID string
	esperar(t, 15*time.Second, func() bool {
		_, data := getJSON(t, fmt.Sprintf("%s/api/historial/salas/%d?pagina=1&tamano=50", base, salaID))
		for _, item := range data["mensajes"].([]any) {
			m := item.(map[string]any)
			if m["texto"] == texto {
				eventID, _ = m["eventId"].(string)
				return eventID != ""
			}
		}
		return false
	})

	esperar(t, 15*time.Second, func() bool {
		_, data := getJSON(t, getenv("EXTERNO_URL", "http://sistema-externo:8080")+"/eventos")
		for _, item := range data["eventos"].([]any) {
			if item.(map[string]any)["eventId"] == eventID {
				return true
			}
		}
		return false
	})

	dup := postJSON(t, getenv("EXTERNO_URL", "http://sistema-externo:8080")+"/webhook", map[string]any{
		"eventId": eventID, "salaId": salaID, "usuario": ana, "texto": texto, "instancia": instAna,
	}, http.StatusOK)
	if dup["duplicado"] != true {
		t.Fatalf("el segundo webhook debía marcarse duplicado: %v", dup)
	}
}

func abrirChat(t *testing.T, base, usuario string) (*websocket.Conn, string) {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(base, "http") + "/ws?usuario=" + usuario
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	for {
		var msg map[string]any
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		if msg["tipo"] == "bienvenida" {
			conn.SetReadDeadline(time.Time{})
			return conn, fmt.Sprint(msg["instancia"])
		}
	}
}

func esperarTipo(t *testing.T, conn *websocket.Conn, tipo string) map[string]any {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	defer conn.SetReadDeadline(time.Time{})
	for {
		var msg map[string]any
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		if msg["tipo"] == "error" {
			t.Fatalf("error de chat: %v", msg["texto"])
		}
		if msg["tipo"] == tipo {
			return msg
		}
	}
}

func esperarMensaje(t *testing.T, conn *websocket.Conn, texto string) map[string]any {
	t.Helper()
	limite := time.Now().Add(2 * time.Second)
	conn.SetReadDeadline(limite)
	defer conn.SetReadDeadline(time.Time{})
	for {
		var msg map[string]any
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		if msg["tipo"] == "mensaje" && msg["texto"] == texto {
			return msg
		}
	}
}

func postJSON(t *testing.T, url string, cuerpo any, estado int) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(cuerpo)
	res, err := http.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data := leer(t, res)
	if res.StatusCode != estado {
		t.Fatalf("POST %s = %d, se esperaba %d: %v", url, res.StatusCode, estado, data)
	}
	return data
}

func getJSON(t *testing.T, url string) (*http.Response, map[string]any) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	data := leer(t, res)
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		t.Fatalf("GET %s = %d: %v", url, res.StatusCode, data)
	}
	res.Body.Close()
	return res, data
}

func leer(t *testing.T, res *http.Response) map[string]any {
	t.Helper()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("json: %v cuerpo=%s", err, raw)
	}
	return data
}

func esperar(t *testing.T, d time.Duration, listo func() bool) {
	t.Helper()
	limite := time.Now().Add(d)
	for time.Now().Before(limite) {
		if listo() {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("se agotó la espera")
}

func getenv(k, defecto string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return defecto
}

// sistema-externo recibe POST /webhook, guarda cada eventId una sola vez
// y los muestra para la revisión del administrador.
package main

import (
	"embed"
	"errors"
	"io/fs"
	"log"
	"net/http"

	"unichat/interno/evento"
	"unichat/interno/web"
)

//go:embed estaticos/*
var archivos embed.FS

var errFalloSimulado = errors.New("fallo simulado")

func main() {
	log.SetPrefix("[externo] ")
	almacen := NuevoAlmacen()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		web.JSON(w, http.StatusOK, map[string]string{"estado": "ok"})
	})
	mux.HandleFunc("POST /webhook", func(w http.ResponseWriter, r *http.Request) {
		var ev evento.Evento
		if err := web.LeerJSON(r, &ev); err != nil || ev.EventID == "" {
			web.Error(w, http.StatusBadRequest, "eventId es obligatorio")
			return
		}
		res, err := almacen.Guardar(ev)
		if errors.Is(err, errFalloSimulado) {
			log.Printf("fallo simulado para eventId=%s", ev.EventID)
			web.Error(w, http.StatusServiceUnavailable, "fallo simulado")
			return
		}
		if res.Duplicado {
			log.Printf("duplicado descartado eventId=%s (total %d)", ev.EventID, res.Total)
			web.JSON(w, http.StatusOK, map[string]any{"aceptado": true, "duplicado": true, "total": res.Total})
			return
		}
		log.Printf("guardado eventId=%s sala=%d de %s", ev.EventID, ev.SalaID, ev.Usuario)
		web.JSON(w, http.StatusCreated, map[string]any{"aceptado": true, "duplicado": false, "total": res.Total})
	})
	mux.HandleFunc("GET /eventos", func(w http.ResponseWriter, r *http.Request) {
		lista, descartados := almacen.Listar()
		web.JSON(w, http.StatusOK, map[string]any{"eventos": lista, "descartados": descartados})
	})
	mux.HandleFunc("POST /admin/fallos", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Cantidad int `json:"cantidad"`
		}
		if err := web.LeerJSON(r, &req); err != nil {
			web.Error(w, http.StatusBadRequest, err.Error())
			return
		}
		almacen.ProgramarFallos(req.Cantidad)
		log.Printf("los próximos %d webhooks fallarán", req.Cantidad)
		web.JSON(w, http.StatusOK, map[string]any{"fallos": req.Cantidad})
	})

	sub, err := fs.Sub(archivos, "estaticos")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("/", http.FileServer(http.FS(sub)))
	web.Ejecutar(web.NuevoServidor(web.EnvInt("PORT", 8080), mux), nil)
}

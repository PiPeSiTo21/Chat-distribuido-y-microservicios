// gateway: entrada de UniChat. Enruta /api/usuarios, /api/salas,
// /api/historial y /ws, y balancea entre las réplicas de Consul.
// También sirve la vista, para que el navegador hable con un solo origen.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"

	"unichat/interno/consul"
	"unichat/interno/web"
)

//go:embed estaticos/*
var archivos embed.FS

func main() {
	servicio := web.Env("SERVICE_NAME", "api-gateway")
	puerto := web.EnvInt("PORT", 8080)
	inst := web.NuevaInstancia(servicio)
	log.SetPrefix("[" + inst.ID + "] ")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()

	cli := consul.NuevoCliente(web.Env("CONSUL_ADDR", "http://localhost:8500"))
	gw := NuevoGateway(inst.ID, cli, "/api", []Ruta{
		{Prefijo: "/api/usuarios", Servicio: web.Env("USUARIOS_SERVICE", "ms-usuarios")},
		{Prefijo: "/api/salas", Servicio: web.Env("SALAS_SERVICE", "ms-salas")},
		{Prefijo: "/api/historial", Servicio: web.Env("HISTORIAL_SERVICE", "ms-historial")},
		{Prefijo: "/ws", Servicio: web.Env("CHAT_SERVICE", "chat-server")},
	})
	gw.Iniciar(ctx)

	mux := http.NewServeMux()
	mux.Handle("/api/", gw)
	mux.Handle("/ws", gw)
	mux.Handle("/ws/", gw)
	inst.Registrar(mux)
	mux.HandleFunc("GET /gateway/instancias", func(w http.ResponseWriter, r *http.Request) {
		web.JSON(w, http.StatusOK, map[string]any{"gateway": inst.ID, "servicios": gw.Estado()})
	})

	sub, err := fs.Sub(archivos, "estaticos")
	if err != nil {
		log.Fatal(err)
	}
	vista := http.FileServer(http.FS(sub))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set(web.HeaderGateway, inst.ID)
		vista.ServeHTTP(w, r)
	}))

	if err := cli.RegistrarConReintentos(ctx, consul.Registro{
		ID: inst.ID, Nombre: servicio, Direccion: web.IPLocal(), Puerto: puerto,
		RutaSalud: "/health", Etiquetas: []string{"gateway"},
	}); err != nil {
		log.Fatalf("registro en Consul: %v", err)
	}

	web.Ejecutar(web.NuevoServidor(puerto, mux), func(ctx context.Context) {
		cancelar()
		if err := cli.DarDeBaja(ctx, inst.ID); err != nil {
			log.Printf("no se pudo dar de baja en Consul: %v", err)
		}
	})
}

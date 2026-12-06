// ms-salas: crear, listar y unirse a salas, y la bandera de notificación.
package main

import (
	"context"
	"log"
	"net/http"

	"unichat/interno/basedatos"
	"unichat/interno/consul"
	"unichat/interno/httpcli"
	"unichat/interno/web"
	"unichat/ms-salas/cliente"
	"unichat/ms-salas/controlador"
	"unichat/ms-salas/fachada"
	"unichat/ms-salas/repositorio"
)

func main() {
	servicio := web.Env("SERVICE_NAME", "ms-salas")
	puerto := web.EnvInt("PORT", 8080)
	inst := web.NuevaInstancia(servicio)
	log.SetPrefix("[" + inst.ID + "] ")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()

	pool, err := basedatos.Conectar(ctx, web.Env("DATABASE_URL",
		"postgres://sd:sd@localhost:5432/salas?sslmode=disable"), 8)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := repositorio.Migrar(ctx, pool); err != nil {
		log.Fatalf("migración: %v", err)
	}

	cliConsul := consul.NuevoCliente(web.Env("CONSUL_ADDR", "http://localhost:8500"))
	balUsuarios := consul.NuevoBalanceador(cliConsul, web.Env("USUARIOS_SERVICE", "ms-usuarios"))
	go balUsuarios.Observar(ctx)

	fach := fachada.Nueva(
		repositorio.NuevoPostgres(pool),
		cliente.NuevoHTTP(httpcli.Nuevo("ms-usuarios", balUsuarios)),
	)

	mux := http.NewServeMux()
	controlador.Nuevo(fach, inst.ID).Registrar(mux)
	inst.Registrar(mux)

	if err := cliConsul.RegistrarConReintentos(ctx, consul.Registro{
		ID: inst.ID, Nombre: servicio, Direccion: web.IPLocal(), Puerto: puerto,
		RutaSalud: "/health", Etiquetas: []string{"api", "salas"},
	}); err != nil {
		log.Fatalf("registro en Consul: %v", err)
	}

	web.Ejecutar(web.NuevoServidor(puerto, inst.Middleware(mux)), func(ctx context.Context) {
		cancelar()
		if err := cliConsul.DarDeBaja(ctx, inst.ID); err != nil {
			log.Printf("no se pudo dar de baja en Consul: %v", err)
		}
	})
}

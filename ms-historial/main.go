// ms-historial persiste los mensajes que llegan por q.historial
// y expone su consulta paginada.
package main

import (
	"context"
	"log"
	"net/http"

	"unichat/interno/basedatos"
	"unichat/interno/consul"
	"unichat/interno/web"
	"unichat/ms-historial/controlador"
	"unichat/ms-historial/fachada"
	"unichat/ms-historial/repositorio"
)

func main() {
	servicio := web.Env("SERVICE_NAME", "ms-historial")
	puerto := web.EnvInt("PORT", 8080)
	inst := web.NuevaInstancia(servicio)
	log.SetPrefix("[" + inst.ID + "] ")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()

	pool, err := basedatos.Conectar(ctx, web.Env("DATABASE_URL",
		"postgres://sd:sd@localhost:5432/historial?sslmode=disable"), 8)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := repositorio.Migrar(ctx, pool); err != nil {
		log.Fatalf("migración: %v", err)
	}

	fach := fachada.Nueva(repositorio.NuevoPostgres(pool))
	go consumir(ctx, web.Env("RABBITMQ_URL", "amqp://unichat:unichat@localhost:5672/"), fach)

	mux := http.NewServeMux()
	controlador.Nuevo(fach).Registrar(mux)
	inst.Registrar(mux)

	cli := consul.NuevoCliente(web.Env("CONSUL_ADDR", "http://localhost:8500"))
	if err := cli.RegistrarConReintentos(ctx, consul.Registro{
		ID: inst.ID, Nombre: servicio, Direccion: web.IPLocal(), Puerto: puerto,
		RutaSalud: "/health", Etiquetas: []string{"api", "historial"},
	}); err != nil {
		log.Fatalf("registro en Consul: %v", err)
	}

	web.Ejecutar(web.NuevoServidor(puerto, inst.Middleware(mux)), func(ctx context.Context) {
		cancelar()
		if err := cli.DarDeBaja(ctx, inst.ID); err != nil {
			log.Printf("no se pudo dar de baja en Consul: %v", err)
		}
	})
}

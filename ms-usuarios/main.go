// ms-usuarios: registro y consulta de usuarios.
//
// Capas, de abajo hacia arriba:
// base de datos → repositorio → fachada → controlador → servidor HTTP.
// La instancia se registra en Consul con el hostname del contenedor.
package main

import (
	"context"
	"log"
	"net/http"

	"unichat/interno/basedatos"
	"unichat/interno/consul"
	"unichat/interno/web"
	"unichat/ms-usuarios/controlador"
	"unichat/ms-usuarios/fachada"
	"unichat/ms-usuarios/repositorio"
)

func main() {
	servicio := web.Env("SERVICE_NAME", "ms-usuarios")
	puerto := web.EnvInt("PORT", 8080)
	inst := web.NuevaInstancia(servicio)
	log.SetPrefix("[" + inst.ID + "] ")

	ctx := context.Background()
	pool, err := basedatos.Conectar(ctx, web.Env("DATABASE_URL",
		"postgres://sd:sd@localhost:5432/usuarios?sslmode=disable"), 8)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := repositorio.Migrar(ctx, pool); err != nil {
		log.Fatalf("migración: %v", err)
	}

	fach := fachada.Nueva(repositorio.NuevoPostgres(pool))
	mux := http.NewServeMux()
	controlador.Nuevo(fach, servicio, inst.ID).Registrar(mux)
	inst.Registrar(mux)

	cli := consul.NuevoCliente(web.Env("CONSUL_ADDR", "http://localhost:8500"))
	if err := cli.RegistrarConReintentos(ctx, consul.Registro{
		ID: inst.ID, Nombre: servicio, Direccion: web.IPLocal(), Puerto: puerto,
		RutaSalud: "/health", Etiquetas: []string{"api", "usuarios"},
	}); err != nil {
		log.Fatalf("registro en Consul: %v", err)
	}

	web.Ejecutar(web.NuevoServidor(puerto, inst.Middleware(mux)), func(ctx context.Context) {
		if err := cli.DarDeBaja(ctx, inst.ID); err != nil {
			log.Printf("no se pudo dar de baja en Consul: %v", err)
		}
	})
}

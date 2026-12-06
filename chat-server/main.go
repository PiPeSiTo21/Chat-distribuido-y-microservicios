// chat-server: WebSocket, pub/sub de Redis y publicación en RabbitMQ.
//
// El estado de la conversación no vive en esta instancia. Por eso un usuario
// en chat-1 y otro en chat-3 se ven, y si esta réplica cae el cliente
// reconecta a otra sin perder la sala.
package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"

	"unichat/interno/consul"
	"unichat/interno/web"
)

func main() {
	servicio := web.Env("SERVICE_NAME", "chat-server")
	puerto := web.EnvInt("PORT", 8080)
	inst := web.NuevaInstancia(servicio)
	log.SetPrefix("[" + inst.ID + "] ")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()

	rdb := redis.NewClient(&redis.Options{
		Addr:        web.Env("REDIS_ADDR", "redis:6379"),
		DialTimeout: 2 * time.Second,
		ReadTimeout: -1, // -1 desactiva el límite: el pub/sub se queda esperando
	})
	defer rdb.Close()
	if err := esperarRedis(ctx, rdb); err != nil {
		log.Fatal(err)
	}

	usuarios, salas := arrancarBalanceadores(ctx, web.Env("CONSUL_ADDR", "http://localhost:8500"))
	srv := nuevoServidor(inst.ID, rdb, usuarios, salas)
	if err := srv.Iniciar(ctx, web.Env("RABBITMQ_URL", "amqp://unichat:unichat@rabbitmq:5672/")); err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", srv.servirWS)
	inst.Registrar(mux)

	cli := consul.NuevoCliente(web.Env("CONSUL_ADDR", "http://localhost:8500"))
	if err := cli.RegistrarConReintentos(ctx, consul.Registro{
		ID: inst.ID, Nombre: servicio, Direccion: web.IPLocal(), Puerto: puerto,
		RutaSalud: "/health", Etiquetas: []string{"chat"},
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

func esperarRedis(ctx context.Context, rdb *redis.Client) error {
	var ultimo error
	for intento := 1; intento <= 30; intento++ {
		ping, cancelar := context.WithTimeout(ctx, 2*time.Second)
		ultimo = rdb.Ping(ping).Err()
		cancelar()
		if ultimo == nil {
			log.Printf("[REDIS] conectado (broker externo)")
			return nil
		}
		log.Printf("Redis no disponible (intento %d/30): %v", intento, ultimo)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return ultimo
}

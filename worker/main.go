// worker-notificaciones consume q.notificaciones y llama a dos webhooks:
// la Bot API de Telegram (solo salas con notificación activa) y el sistema externo.
package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"unichat/interno/consul"
	"unichat/interno/httpcli"
	"unichat/interno/web"
)

func main() {
	log.SetPrefix("[worker] ")
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()

	token := web.Env("TELEGRAM_TOKEN", "")
	chatID := web.Env("TELEGRAM_CHAT_ID", "")
	tokenListo := token != "" && chatID != ""
	if !tokenListo {
		log.Printf("TELEGRAM_TOKEN o TELEGRAM_CHAT_ID vacíos: el chat funciona, pero no se llama a la Bot API. Copia .env.example a .env y reinicia el worker.")
	}

	cli := consul.NuevoCliente(web.Env("CONSUL_ADDR", "http://localhost:8500"))
	bal := consul.NuevoBalanceador(cli, web.Env("SALAS_SERVICE", "ms-salas"))
	go bal.Observar(ctx)

	d := &despacho{
		salas:         httpcli.Nuevo("ms-salas", bal),
		telegram:      NuevoTelegram(web.Env("TELEGRAM_API_URL", "https://api.telegram.org"), token, chatID, nil),
		tokenListo:    tokenListo,
		externoURL:    web.Env("EXTERNO_URL", "http://sistema-externo:8080/webhook"),
		http:          &http.Client{Timeout: 8 * time.Second},
		maxIntentos:   web.EnvInt("WORKER_MAX_INTENTOS", 4),
		esperaInicial: time.Duration(web.EnvInt("WORKER_ESPERA_INICIAL_MS", 500)) * time.Millisecond,
	}

	go func() {
		for ctx.Err() == nil {
			if err := d.ciclo(ctx, web.Env("RABBITMQ_URL", "amqp://unichat:unichat@rabbitmq:5672/")); err != nil && ctx.Err() == nil {
				log.Printf("consumidor detenido: %v; reconecto en 2s", err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
			}
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		web.JSON(w, http.StatusOK, map[string]any{"estado": "ok", "telegram": tokenListo})
	})
	web.Ejecutar(web.NuevoServidor(web.EnvInt("PORT", 8080), mux), func(context.Context) { cancelar() })
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"unichat/interno/evento"
	"unichat/interno/rabbit"
	"unichat/ms-historial/fachada"
	"unichat/ms-historial/modelo"
)

// consumir lee q.historial con ack manual. Si este proceso está detenido,
// los mensajes siguen en la cola y se guardan cuando vuelve.
func consumir(ctx context.Context, url string, fach *fachada.Fachada) {
	for ctx.Err() == nil {
		if err := ciclo(ctx, url, fach); err != nil && ctx.Err() == nil {
			log.Printf("[HISTORIAL] consumidor detenido: %v; reconecto en 2s", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func ciclo(ctx context.Context, url string, fach *fachada.Fachada) error {
	conn, err := rabbit.Conectar(url)
	if err != nil {
		return err
	}
	defer conn.Close()
	ch, err := rabbit.Canal(conn)
	if err != nil {
		return err
	}
	defer ch.Close()
	if err := ch.Qos(1, 0, false); err != nil {
		return err
	}
	entregas, err := ch.Consume(rabbit.ColaHistorial, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	log.Printf("[HISTORIAL] consumiendo %s (ack manual)", rabbit.ColaHistorial)

	cierre := conn.NotifyClose(make(chan *amqp.Error, 1))
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-cierre:
			if err == nil {
				return errors.New("conexión cerrada")
			}
			return err
		case d, ok := <-entregas:
			if !ok {
				return errors.New("canal de entregas cerrado")
			}
			procesarEntrega(ctx, fach, d)
		}
	}
}

func procesarEntrega(ctx context.Context, fach *fachada.Fachada, d amqp.Delivery) {
	var ev evento.Evento
	if err := json.Unmarshal(d.Body, &ev); err != nil {
		log.Printf("[HISTORIAL] mensaje ilegible, se descarta: %v", err)
		_ = d.Ack(false)
		return
	}
	err := fach.Guardar(ctx, ev)
	if err == nil {
		log.Printf("[HISTORIAL] guardado eventId=%s sala=%d usuario=%s vía %s", ev.EventID, ev.SalaID, ev.Usuario, ev.Instancia)
		_ = d.Ack(false)
		return
	}
	if errors.Is(err, modelo.ErrEventoInvalido) {
		log.Printf("[HISTORIAL] evento inválido eventId=%q, se descarta", ev.EventID)
		_ = d.Ack(false)
		return
	}
	log.Printf("[HISTORIAL] no se pudo guardar eventId=%s: %v; se reencola", ev.EventID, err)
	time.Sleep(time.Second)
	_ = d.Nack(false, true)
}

// Package rabbit declara la topología del enunciado y publica eventos.
//
//	exchange chat.events (fanout, durable)
//	  ├── q.historial          la consume ms-historial
//	  └── q.notificaciones     la consume el worker; si se rechaza, va a la DLQ
//	exchange chat.dlx (direct)
//	  └── q.notificaciones.dlq
package rabbit

import (
	"context"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	ExchangeEventos    = "chat.events"
	ExchangeDLX        = "chat.dlx"
	ColaHistorial      = "q.historial"
	ColaNotificaciones = "q.notificaciones"
	ColaDLQ            = "q.notificaciones.dlq"
	RutaDLQ            = "notificaciones"
)

// Conectar reintenta el dial mientras RabbitMQ pasa el healthcheck.
func Conectar(url string) (*amqp.Connection, error) {
	var ultimo error
	for intento := 1; intento <= 30; intento++ {
		conn, err := amqp.Dial(url)
		if err == nil {
			return conn, nil
		}
		ultimo = err
		log.Printf("RabbitMQ no disponible (intento %d/30): %v", intento, err)
		time.Sleep(time.Second)
	}
	return nil, ultimo
}

// Canal abre un canal y declara exchanges y colas. Es idempotente.
func Canal(conn *amqp.Connection) (*amqp.Channel, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := Declarar(ch); err != nil {
		ch.Close()
		return nil, err
	}
	return ch, nil
}

// Declarar crea la topología durable del enunciado.
func Declarar(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(ExchangeEventos, "fanout", true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.ExchangeDeclare(ExchangeDLX, "direct", true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(ColaHistorial, true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.QueueBind(ColaHistorial, "", ExchangeEventos, false, nil); err != nil {
		return err
	}
	args := amqp.Table{
		"x-dead-letter-exchange":    ExchangeDLX,
		"x-dead-letter-routing-key": RutaDLQ,
	}
	if _, err := ch.QueueDeclare(ColaNotificaciones, true, false, false, false, args); err != nil {
		return err
	}
	if err := ch.QueueBind(ColaNotificaciones, "", ExchangeEventos, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(ColaDLQ, true, false, false, false, nil); err != nil {
		return err
	}
	return ch.QueueBind(ColaDLQ, RutaDLQ, ExchangeDLX, false, nil)
}

// Publicar envía el cuerpo al exchange fanout, de forma durable.
func Publicar(ctx context.Context, ch *amqp.Channel, eventID string, cuerpo []byte) error {
	return ch.PublishWithContext(ctx, ExchangeEventos, "", false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    eventID,
		Body:         cuerpo,
		Timestamp:    time.Now(),
	})
}

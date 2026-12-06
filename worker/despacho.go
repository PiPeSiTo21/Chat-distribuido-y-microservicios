package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"unichat/interno/evento"
	"unichat/interno/httpcli"
	"unichat/interno/rabbit"
)

// despacho entrega cada evento al bot de Telegram (si la sala lo pide)
// y al sistema externo. Reintenta con espera creciente y, si se agota,
// rechaza el mensaje para que RabbitMQ lo mueva a la DLQ.
type despacho struct {
	salas         *httpcli.Cliente
	telegram      *Telegram
	tokenListo    bool
	externoURL    string
	http          *http.Client
	maxIntentos   int
	esperaInicial time.Duration
}

type salaVista struct {
	Nombre    string `json:"nombre"`
	Notificar bool   `json:"notificar"`
}

func (d *despacho) ciclo(ctx context.Context, amqpURL string) error {
	conn, err := rabbit.Conectar(amqpURL)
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
	entregas, err := ch.Consume(rabbit.ColaNotificaciones, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	log.Printf("[WORKER] consumiendo %s con ack manual; la DLQ es %s", rabbit.ColaNotificaciones, rabbit.ColaDLQ)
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
		case entrega, ok := <-entregas:
			if !ok {
				return errors.New("canal de entregas cerrado")
			}
			d.procesar(ctx, entrega)
		}
	}
}

func (d *despacho) procesar(ctx context.Context, entrega amqp.Delivery) {
	var ev evento.Evento
	if err := json.Unmarshal(entrega.Body, &ev); err != nil {
		log.Printf("[WORKER] mensaje ilegible, se envía a la DLQ: %v", err)
		_ = entrega.Nack(false, false)
		return
	}
	log.Printf("[WORKER] recibido eventId=%s sala=%d de %s vía %s", ev.EventID, ev.SalaID, ev.Usuario, ev.Instancia)

	telegramListo := false
	espera := d.esperaInicial
	for intento := 1; intento <= d.maxIntentos; intento++ {
		err := d.entregar(ctx, ev, &telegramListo)
		if err == nil {
			log.Printf("[WORKER] entregado eventId=%s (intento %d)", ev.EventID, intento)
			_ = entrega.Ack(false)
			return
		}
		var permanente *ErrorPermanente
		if errors.As(err, &permanente) {
			log.Printf("[WORKER] error permanente eventId=%s: %v → DLQ", ev.EventID, permanente)
			_ = entrega.Nack(false, false)
			return
		}
		if intento == d.maxIntentos {
			log.Printf("[WORKER] intentos agotados eventId=%s: %v → DLQ", ev.EventID, err)
			_ = entrega.Nack(false, false)
			return
		}
		var temporal *ErrorTemporal
		pausa := espera
		if errors.As(err, &temporal) && temporal.Espera > pausa {
			pausa = temporal.Espera
		}
		log.Printf("[WORKER] error temporal eventId=%s (intento %d/%d): %v → reintento en %s",
			ev.EventID, intento, d.maxIntentos, err, pausa)
		select {
		case <-ctx.Done():
			_ = entrega.Nack(false, true)
			return
		case <-time.After(pausa):
		}
		espera *= 2
	}
}

func (d *despacho) entregar(ctx context.Context, ev evento.Evento, telegramListo *bool) error {
	sala, err := d.buscarSala(ctx, ev.SalaID)
	if err != nil {
		return err
	}
	// El sistema externo va primero: es idempotente por eventId, así un
	// reintento por culpa de Telegram no duplica el registro.
	if err := d.webhook(ctx, ev); err != nil {
		return err
	}
	if sala.Notificar && d.tokenListo && !*telegramListo {
		texto := fmt.Sprintf("%s en «%s»: %s\n(vía %s)", ev.Usuario, nombreSala(sala.Nombre, ev.SalaNombre), ev.Texto, ev.Instancia)
		id, err := d.telegram.Enviar(ctx, texto)
		if err != nil {
			return err
		}
		*telegramListo = true
		log.Printf("[WORKER] Telegram message_id=%d eventId=%s", id, ev.EventID)
	}
	if sala.Notificar && !d.tokenListo {
		log.Printf("[WORKER] sala %d tiene notificación activa, pero TELEGRAM_TOKEN o TELEGRAM_CHAT_ID están vacíos; no se llama a la Bot API", ev.SalaID)
	}
	if !sala.Notificar {
		log.Printf("[WORKER] sala %d sin notificación; no se envía a Telegram", ev.SalaID)
	}
	return nil
}

func (d *despacho) buscarSala(ctx context.Context, id int64) (salaVista, error) {
	if id <= 0 {
		return salaVista{}, &ErrorPermanente{Mensaje: "sala inválida"}
	}
	res, err := d.salas.Hacer(ctx, http.MethodGet, fmt.Sprintf("/salas/%d", id), nil)
	if err != nil {
		return salaVista{}, &ErrorTemporal{Mensaje: err.Error()}
	}
	if res.Estado == http.StatusNotFound {
		log.Printf("[WORKER] la sala %d ya no existe; se notifica solo al sistema externo", id)
		return salaVista{Notificar: false}, nil
	}
	if res.Estado >= 500 || res.Estado == http.StatusTooManyRequests {
		return salaVista{}, &ErrorTemporal{Mensaje: fmt.Sprintf("ms-salas respondió %d", res.Estado)}
	}
	if res.Estado != http.StatusOK {
		return salaVista{}, &ErrorPermanente{Mensaje: fmt.Sprintf("ms-salas respondió %d", res.Estado)}
	}
	var sala salaVista
	if err := json.Unmarshal(res.Cuerpo, &sala); err != nil {
		return salaVista{}, &ErrorPermanente{Mensaje: "respuesta de ms-salas ilegible"}
	}
	return sala, nil
}

func (d *despacho) webhook(ctx context.Context, ev evento.Evento) error {
	cuerpo, err := json.Marshal(ev)
	if err != nil {
		return &ErrorPermanente{Mensaje: err.Error()}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.externoURL, bytes.NewReader(cuerpo))
	if err != nil {
		return &ErrorPermanente{Mensaje: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.http.Do(req)
	if err != nil {
		return &ErrorTemporal{Mensaje: "sistema externo no alcanzable: " + err.Error()}
	}
	defer resp.Body.Close()
	datos, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated {
		log.Printf("[WORKER] sistema externo aceptó eventId=%s (%d) %s", ev.EventID, resp.StatusCode, truncar(datos))
		return nil
	}
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return &ErrorTemporal{Mensaje: fmt.Sprintf("webhook %d: %s", resp.StatusCode, truncar(datos))}
	}
	return &ErrorPermanente{Mensaje: fmt.Sprintf("webhook %d: %s", resp.StatusCode, truncar(datos))}
}

func nombreSala(deSala, delEvento string) string {
	if deSala != "" {
		return deSala
	}
	if delEvento != "" {
		return delEvento
	}
	return "sala"
}

func truncar(b []byte) string {
	s := string(b)
	if len(s) > 180 {
		return s[:180]
	}
	return s
}

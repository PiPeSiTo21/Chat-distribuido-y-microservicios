// Package evento es el mensaje que viaja por Redis (tiempo real) y por
// RabbitMQ (historial y webhooks). El eventId permite descartar duplicados.
package evento

import (
	"crypto/rand"
	"fmt"
	"time"
)

// Evento es un mensaje de chat ya aceptado por una instancia.
type Evento struct {
	EventID    string    `json:"eventId"`
	SalaID     int64     `json:"salaId"`
	SalaNombre string    `json:"salaNombre"`
	Usuario    string    `json:"usuario"`
	Texto      string    `json:"texto"`
	Instancia  string    `json:"instancia"`
	Fecha      time.Time `json:"fecha"`
}

// NuevoID genera un identificador único del evento (UUID v4).
func NuevoID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("evt-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

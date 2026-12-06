package dto

import "time"

// Mensaje es lo que ve el cliente al consultar el historial.
type Mensaje struct {
	ID         int64     `json:"id"`
	EventID    string    `json:"eventId"`
	SalaID     int64     `json:"salaId"`
	SalaNombre string    `json:"salaNombre"`
	Usuario    string    `json:"usuario"`
	Texto      string    `json:"texto"`
	Instancia  string    `json:"instancia"`
	Fecha      time.Time `json:"fecha"`
}

// Pagina es la respuesta de GET /historial/salas/{id}.
type Pagina struct {
	SalaID   int64     `json:"salaId"`
	Pagina   int       `json:"pagina"`
	Tamano   int       `json:"tamano"`
	Total    int       `json:"total"`
	Mensajes []Mensaje `json:"mensajes"`
}

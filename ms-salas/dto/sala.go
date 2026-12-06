package dto

import "time"

// Sala es la representación que sale por la API.
type Sala struct {
	ID        int64     `json:"id"`
	Nombre    string    `json:"nombre"`
	Creador   string    `json:"creador"`
	Notificar bool      `json:"notificar"`
	Miembros  int       `json:"miembros"`
	Nombres   []string  `json:"nombres,omitempty"`
	Unido     bool      `json:"unido"`
	CreadoEn  time.Time `json:"creadoEn"`
}

// CrearSala es el cuerpo de POST /salas.
type CrearSala struct {
	Nombre  string `json:"nombre"`
	Creador string `json:"creador"`
}

// Unirse es el cuerpo de POST /salas/{id}/miembros.
type Unirse struct {
	Usuario string `json:"usuario"`
}

// Notificacion es el cuerpo de PATCH /salas/{id}/notificacion.
type Notificacion struct {
	Notificar bool `json:"notificar"`
}

package dto

import "time"

// Usuario es la representación que sale por la API.
type Usuario struct {
	ID        int64     `json:"id"`
	Nombre    string    `json:"nombre"`
	CreadoEn  time.Time `json:"creadoEn"`
	Instancia string    `json:"instancia,omitempty"`
}

// CrearUsuario es el cuerpo de POST /usuarios.
type CrearUsuario struct {
	Nombre string `json:"nombre"`
}

// Replica identifica qué instancia atendió la petición.
// Sirve para comprobar el balanceo dentro del gateway.
type Replica struct {
	Servicio  string `json:"servicio"`
	Instancia string `json:"instancia"`
}

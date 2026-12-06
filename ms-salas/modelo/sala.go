package modelo

import (
	"errors"
	"fmt"
	"time"
)

// Sala es un espacio de conversación. Notificar indica si sus mensajes
// se reenvían al grupo de Telegram.
type Sala struct {
	ID        int64
	Nombre    string
	Creador   string
	Notificar bool
	CreadoEn  time.Time
	Miembros  []string
	Conteo    int
	Unido     bool
}

var (
	ErrNoEncontrada        = errors.New("sala no encontrada")
	ErrDuplicada           = errors.New("ya existe una sala con ese nombre")
	ErrUsuarioNoRegistrado = errors.New("el usuario no está registrado")
)

// ErrValidacion indica un dato de entrada inválido (HTTP 400).
type ErrValidacion struct {
	Campo   string
	Mensaje string
}

func (e *ErrValidacion) Error() string { return fmt.Sprintf("%s: %s", e.Campo, e.Mensaje) }

// Validacion crea un error de validación.
func Validacion(campo, mensaje string) error {
	return &ErrValidacion{Campo: campo, Mensaje: mensaje}
}

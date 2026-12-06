// Package modelo define la entidad Usuario y los errores de dominio.
package modelo

import (
	"errors"
	"fmt"
	"time"
)

// Usuario es la cuenta con la que una persona entra al chat.
type Usuario struct {
	ID       int64
	Nombre   string
	CreadoEn time.Time
}

var (
	ErrNoEncontrado = errors.New("usuario no encontrado")
	ErrDuplicado    = errors.New("el nombre de usuario ya existe")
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

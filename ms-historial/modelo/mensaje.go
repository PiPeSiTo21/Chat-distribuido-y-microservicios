package modelo

import (
	"errors"
	"fmt"
	"time"
)

// Mensaje es un evento de chat ya persistido.
type Mensaje struct {
	ID         int64
	EventID    string
	SalaID     int64
	SalaNombre string
	Usuario    string
	Texto      string
	Instancia  string
	Fecha      time.Time
}

// Pagina es un trozo del historial, del más antiguo al más reciente dentro de la página.
type Pagina struct {
	SalaID   int64
	Pagina   int
	Tamano   int
	Total    int
	Mensajes []Mensaje
}

// ErrValidacion indica un dato de consulta inválido.
type ErrValidacion struct {
	Campo   string
	Mensaje string
}

func (e *ErrValidacion) Error() string { return fmt.Sprintf("%s: %s", e.Campo, e.Mensaje) }

// Validacion crea un error de validación.
func Validacion(campo, mensaje string) error {
	return &ErrValidacion{Campo: campo, Mensaje: mensaje}
}

// ErrEventoInvalido es un mensaje de la cola que no se puede guardar (no se reencola).
var ErrEventoInvalido = errors.New("evento inválido")

package fachada

import (
	"context"
	"strings"
	"time"

	"unichat/interno/evento"
	"unichat/ms-historial/dto"
	"unichat/ms-historial/modelo"
	"unichat/ms-historial/repositorio"
)

const tamanoDefecto = 50

// Fachada valida consultas y eventos antes de tocar la base.
type Fachada struct {
	repo repositorio.Repositorio
}

// Nueva crea la fachada.
func Nueva(repo repositorio.Repositorio) *Fachada { return &Fachada{repo: repo} }

// Guardar persiste un evento recibido de RabbitMQ.
func (f *Fachada) Guardar(ctx context.Context, ev evento.Evento) error {
	if strings.TrimSpace(ev.EventID) == "" || ev.SalaID <= 0 || strings.TrimSpace(ev.Texto) == "" || strings.TrimSpace(ev.Usuario) == "" {
		return modelo.ErrEventoInvalido
	}
	if ev.Fecha.IsZero() {
		ev.Fecha = time.Now()
	}
	if ev.SalaNombre == "" {
		ev.SalaNombre = "sala"
	}
	return f.repo.Guardar(ctx, ev)
}

// Consultar devuelve una página del historial. La página 1 son los últimos mensajes.
func (f *Fachada) Consultar(ctx context.Context, salaID int64, pagina, tamano int) (dto.Pagina, error) {
	if salaID <= 0 {
		return dto.Pagina{}, modelo.Validacion("salaId", "debe ser positivo")
	}
	if pagina < 1 {
		pagina = 1
	}
	if tamano < 1 || tamano > tamanoDefecto {
		tamano = tamanoDefecto
	}
	offset := (pagina - 1) * tamano
	lista, total, err := f.repo.Listar(ctx, salaID, tamano, offset)
	if err != nil {
		return dto.Pagina{}, err
	}
	msgs := make([]dto.Mensaje, len(lista))
	for i, m := range lista {
		msgs[i] = dto.Mensaje{
			ID: m.ID, EventID: m.EventID, SalaID: m.SalaID, SalaNombre: m.SalaNombre,
			Usuario: m.Usuario, Texto: m.Texto, Instancia: m.Instancia, Fecha: m.Fecha,
		}
	}
	return dto.Pagina{SalaID: salaID, Pagina: pagina, Tamano: tamano, Total: total, Mensajes: msgs}, nil
}

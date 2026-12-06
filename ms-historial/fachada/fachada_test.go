package fachada

import (
	"context"
	"errors"
	"testing"
	"time"

	"unichat/interno/evento"
	"unichat/ms-historial/modelo"
)

type repoFalso struct {
	guardados []evento.Evento
	pagina    []modelo.Mensaje
	total     int
}

func (r *repoFalso) Guardar(_ context.Context, ev evento.Evento) error {
	r.guardados = append(r.guardados, ev)
	return nil
}

func (r *repoFalso) Listar(_ context.Context, salaID int64, limite, offset int) ([]modelo.Mensaje, int, error) {
	if salaID != 7 {
		tSala := salaID
		_ = tSala
	}
	_ = limite
	_ = offset
	if r.pagina == nil {
		return []modelo.Mensaje{}, r.total, nil
	}
	return r.pagina, r.total, nil
}

func TestGuardarRechazaEventoSinID(t *testing.T) {
	f := Nueva(&repoFalso{})
	err := f.Guardar(context.Background(), evento.Evento{SalaID: 1, Usuario: "Ana", Texto: "hola"})
	if !errors.Is(err, modelo.ErrEventoInvalido) {
		t.Fatalf("se obtuvo %v", err)
	}
}

func TestConsultarNormalizaPaginacion(t *testing.T) {
	repo := &repoFalso{
		total: 80,
		pagina: []modelo.Mensaje{{
			ID: 1, EventID: "e1", SalaID: 7, Usuario: "Ana", Texto: "hola", Fecha: time.Now(),
		}},
	}
	f := Nueva(repo)
	pag, err := f.Consultar(context.Background(), 7, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	if pag.Pagina != 1 || pag.Tamano != 50 || pag.Total != 80 || len(pag.Mensajes) != 1 {
		t.Fatalf("página inesperada: %+v", pag)
	}
}

func TestConsultarSalaInvalida(t *testing.T) {
	f := Nueva(&repoFalso{})
	_, err := f.Consultar(context.Background(), 0, 1, 50)
	var val *modelo.ErrValidacion
	if !errors.As(err, &val) {
		t.Fatalf("se obtuvo %v", err)
	}
}

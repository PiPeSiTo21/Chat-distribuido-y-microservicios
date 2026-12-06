package main

import (
	"errors"
	"testing"
	"time"

	"unichat/interno/evento"
)

func TestIdempotenciaPorEventID(t *testing.T) {
	a := NuevoAlmacen()
	ev := evento.Evento{EventID: "abc", SalaID: 1, Usuario: "Ana", Texto: "hola", Instancia: "chat-1", Fecha: time.Now()}
	r1, err := a.Guardar(ev)
	if err != nil || r1.Duplicado || r1.Total != 1 {
		t.Fatalf("primer guardado: %+v %v", r1, err)
	}
	r2, err := a.Guardar(ev)
	if err != nil || !r2.Duplicado || r2.Total != 1 || r2.Descartados != 1 {
		t.Fatalf("duplicado: %+v %v", r2, err)
	}
	lista, descartados := a.Listar()
	if len(lista) != 1 || descartados != 1 || lista[0].EventID != "abc" {
		t.Fatalf("lista=%v descartados=%d", lista, descartados)
	}
}

func TestFalloSimulado(t *testing.T) {
	a := NuevoAlmacen()
	a.ProgramarFallos(1)
	_, err := a.Guardar(evento.Evento{EventID: "x"})
	if !errors.Is(err, errFalloSimulado) {
		t.Fatalf("se obtuvo %v", err)
	}
	if _, err := a.Guardar(evento.Evento{EventID: "x"}); err != nil {
		t.Fatal(err)
	}
}

package main

import (
	"sync"

	"unichat/interno/evento"
)

// Almacen guarda los webhooks y descarta un eventId repetido.
type Almacen struct {
	mu         sync.Mutex
	lista      []evento.Evento
	vistos     map[string]struct{}
	duplicados int
	fallos     int
}

// NuevoAlmacen crea el almacén en memoria de este proceso.
func NuevoAlmacen() *Almacen {
	return &Almacen{vistos: map[string]struct{}{}}
}

// Resultado dice si el evento era nuevo.
type Resultado struct {
	Duplicado   bool
	Total       int
	Descartados int
}

// Guardar acepta el evento. Si el eventId ya estaba, no lo vuelve a guardar.
// Si hay fallos simulados pendientes, rechaza con un error temporal.
func (a *Almacen) Guardar(ev evento.Evento) (Resultado, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fallos > 0 {
		a.fallos--
		return Resultado{}, errFalloSimulado
	}
	if _, ok := a.vistos[ev.EventID]; ok {
		a.duplicados++
		return Resultado{Duplicado: true, Total: len(a.lista), Descartados: a.duplicados}, nil
	}
	a.vistos[ev.EventID] = struct{}{}
	a.lista = append(a.lista, ev)
	return Resultado{Total: len(a.lista), Descartados: a.duplicados}, nil
}

// Listar devuelve una copia, del más reciente al más antiguo, y cuántos duplicados se descartaron.
func (a *Almacen) Listar() ([]evento.Evento, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]evento.Evento, len(a.lista))
	for i := range a.lista {
		out[len(a.lista)-1-i] = a.lista[i]
	}
	return out, a.duplicados
}

// ProgramarFallos hace que los próximos n webhooks respondan error.
func (a *Almacen) ProgramarFallos(n int) {
	if n < 0 {
		n = 0
	}
	a.mu.Lock()
	a.fallos += n
	a.mu.Unlock()
}

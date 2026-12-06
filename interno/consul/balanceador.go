package consul

import (
	"context"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// Balanceador mantiene la lista de instancias sanas de un servicio
// y elige destino con round robin (balanceo del lado del cliente).
type Balanceador struct {
	servicio string
	consul   *Cliente

	mu         sync.RWMutex
	instancias []Instancia

	siguiente atomic.Uint64
}

// NuevoBalanceador crea un balanceador para el servicio indicado.
func NuevoBalanceador(c *Cliente, servicio string) *Balanceador {
	return &Balanceador{servicio: servicio, consul: c}
}

// Servicio devuelve el nombre lógico del servicio balanceado.
func (b *Balanceador) Servicio() string { return b.servicio }

// Observar actualiza la lista de instancias hasta que se cancele ctx.
func (b *Balanceador) Observar(ctx context.Context) {
	var indice uint64
	for ctx.Err() == nil {
		lista, nuevo, err := b.consul.sanas(ctx, b.servicio, indice)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("[balanceador %s] error consultando Consul: %v", b.servicio, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		if nuevo < indice {
			nuevo = 0
		}
		indice = nuevo
		b.actualizar(lista)
	}
}

func (b *Balanceador) actualizar(lista []Instancia) {
	b.mu.Lock()
	cambio := !iguales(b.instancias, lista)
	b.instancias = lista
	b.mu.Unlock()
	if cambio {
		ids := make([]string, len(lista))
		for i, inst := range lista {
			ids[i] = inst.ID
		}
		log.Printf("[balanceador %s] instancias sanas: %v", b.servicio, ids)
	}
}

// Siguiente devuelve la próxima instancia según round robin.
func (b *Balanceador) Siguiente() (Instancia, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	n := len(b.instancias)
	if n == 0 {
		return Instancia{}, fmt.Errorf("%s: %w", b.servicio, ErrSinInstancias)
	}
	i := (b.siguiente.Add(1) - 1) % uint64(n)
	return b.instancias[i], nil
}

// Instancias devuelve una copia de la lista actual.
func (b *Balanceador) Instancias() []Instancia {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]Instancia(nil), b.instancias...)
}

func (b *Balanceador) fijar(lista []Instancia) { b.actualizar(lista) }

func iguales(a, b []Instancia) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

package consul

import (
	"errors"
	"testing"
)

func TestRoundRobinReparteParejo(t *testing.T) {
	b := NuevoBalanceador(nil, "ms-usuarios")
	b.fijar([]Instancia{{ID: "usuarios-1"}, {ID: "usuarios-2"}})

	conteo := map[string]int{}
	for i := 0; i < 200; i++ {
		inst, err := b.Siguiente()
		if err != nil {
			t.Fatal(err)
		}
		conteo[inst.ID]++
	}
	for id, n := range conteo {
		if n != 100 {
			t.Errorf("%s recibió %d peticiones, se esperaban 100", id, n)
		}
	}
}

func TestSinInstancias(t *testing.T) {
	b := NuevoBalanceador(nil, "ms-usuarios")
	if _, err := b.Siguiente(); !errors.Is(err, ErrSinInstancias) {
		t.Fatalf("se esperaba ErrSinInstancias, se obtuvo %v", err)
	}
}

func TestCaidaDeInstancia(t *testing.T) {
	b := NuevoBalanceador(nil, "chat-server")
	b.fijar([]Instancia{{ID: "chat-1"}, {ID: "chat-2"}, {ID: "chat-3"}})
	b.fijar([]Instancia{{ID: "chat-2"}, {ID: "chat-3"}})
	for i := 0; i < 10; i++ {
		inst, _ := b.Siguiente()
		if inst.ID == "chat-1" {
			t.Fatalf("se envió tráfico a chat-1, que ya no está sana")
		}
	}
}

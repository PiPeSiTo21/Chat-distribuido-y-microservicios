package main

import "testing"

func TestQuitarPrefijo(t *testing.T) {
	casos := []struct{ ruta, quitar, espera string }{
		{"/api/usuarios/ana", "/api", "/usuarios/ana"},
		{"/api/salas/1/miembros", "/api", "/salas/1/miembros"},
		{"/api/historial/salas/3", "/api", "/historial/salas/3"},
		{"/ws", "/api", "/ws"},
		{"/api", "/api", "/"},
	}
	for _, c := range casos {
		if got := quitarPrefijo(c.ruta, c.quitar); got != c.espera {
			t.Errorf("quitarPrefijo(%q, %q) = %q, se esperaba %q", c.ruta, c.quitar, got, c.espera)
		}
	}
}

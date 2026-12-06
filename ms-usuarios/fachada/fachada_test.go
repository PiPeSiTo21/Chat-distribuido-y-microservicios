package fachada

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"unichat/ms-usuarios/modelo"
	"unichat/ms-usuarios/repositorio"
)

type falso struct {
	mu       sync.Mutex
	usuarios map[string]modelo.Usuario
	seq      int64
}

func nuevoFalso() *falso { return &falso{usuarios: map[string]modelo.Usuario{}} }

func (f *falso) Crear(_ context.Context, nombre string) (modelo.Usuario, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	clave := lower(nombre)
	if _, ok := f.usuarios[clave]; ok {
		return modelo.Usuario{}, modelo.ErrDuplicado
	}
	f.seq++
	u := modelo.Usuario{ID: f.seq, Nombre: nombre, CreadoEn: time.Now()}
	f.usuarios[clave] = u
	return u, nil
}

func (f *falso) Obtener(_ context.Context, nombre string) (modelo.Usuario, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.usuarios[lower(nombre)]
	if !ok {
		return modelo.Usuario{}, modelo.ErrNoEncontrado
	}
	return u, nil
}

func lower(s string) string {
	out := []rune(s)
	for i, r := range out {
		if r >= 'A' && r <= 'Z' {
			out[i] = r + 32
		}
	}
	return string(out)
}

var _ repositorio.Repositorio = (*falso)(nil)

func TestRegistrarYDuplicado(t *testing.T) {
	f := Nueva(nuevoFalso())
	u, err := f.Registrar(context.Background(), " Ana ")
	if err != nil {
		t.Fatal(err)
	}
	if u.Nombre != "Ana" {
		t.Fatalf("nombre = %q", u.Nombre)
	}
	_, err = f.Registrar(context.Background(), "ana")
	if !errors.Is(err, modelo.ErrDuplicado) {
		t.Fatalf("se esperaba duplicado, se obtuvo %v", err)
	}
}

func TestNombreInvalido(t *testing.T) {
	f := Nueva(nuevoFalso())
	_, err := f.Registrar(context.Background(), "a")
	var val *modelo.ErrValidacion
	if !errors.As(err, &val) {
		t.Fatalf("se esperaba validación, se obtuvo %v", err)
	}
}

func TestObtener(t *testing.T) {
	f := Nueva(nuevoFalso())
	if _, err := f.Registrar(context.Background(), "Luis"); err != nil {
		t.Fatal(err)
	}
	u, err := f.Obtener(context.Background(), "luis")
	if err != nil {
		t.Fatal(err)
	}
	if u.Nombre != "Luis" {
		t.Fatalf("nombre = %q", u.Nombre)
	}
}

package fachada

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"unichat/ms-salas/modelo"
)

type repoFalso struct {
	mu    sync.Mutex
	salas map[int64]modelo.Sala
	seq   int64
}

func nuevoRepo() *repoFalso { return &repoFalso{salas: map[int64]modelo.Sala{}} }

func (r *repoFalso) Crear(_ context.Context, nombre, creador string) (modelo.Sala, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.salas {
		if strings.EqualFold(s.Nombre, nombre) {
			return modelo.Sala{}, modelo.ErrDuplicada
		}
	}
	r.seq++
	s := modelo.Sala{
		ID: r.seq, Nombre: nombre, Creador: creador, Notificar: true,
		CreadoEn: time.Now(), Miembros: []string{creador}, Conteo: 1, Unido: true,
	}
	r.salas[s.ID] = s
	return s, nil
}

func (r *repoFalso) Listar(_ context.Context, usuario string) ([]modelo.Sala, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []modelo.Sala
	for _, s := range r.salas {
		copia := s
		copia.Miembros = nil
		copia.Unido = false
		for _, m := range s.Miembros {
			if m == usuario {
				copia.Unido = true
			}
		}
		out = append(out, copia)
	}
	return out, nil
}

func (r *repoFalso) Obtener(_ context.Context, id int64) (modelo.Sala, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.salas[id]
	if !ok {
		return modelo.Sala{}, modelo.ErrNoEncontrada
	}
	return s, nil
}

func (r *repoFalso) Unir(_ context.Context, id int64, usuario string) (modelo.Sala, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.salas[id]
	if !ok {
		return modelo.Sala{}, modelo.ErrNoEncontrada
	}
	for _, m := range s.Miembros {
		if m == usuario {
			s.Unido = true
			return s, nil
		}
	}
	s.Miembros = append(s.Miembros, usuario)
	s.Conteo = len(s.Miembros)
	s.Unido = true
	r.salas[id] = s
	return s, nil
}

func (r *repoFalso) Notificar(_ context.Context, id int64, activa bool) (modelo.Sala, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.salas[id]
	if !ok {
		return modelo.Sala{}, modelo.ErrNoEncontrada
	}
	s.Notificar = activa
	r.salas[id] = s
	return s, nil
}

type usuariosFalsos struct{ nombres map[string]string }

func (u usuariosFalsos) Buscar(_ context.Context, nombre string) (string, error) {
	if canon, ok := u.nombres[strings.ToLower(strings.TrimSpace(nombre))]; ok {
		return canon, nil
	}
	return "", modelo.ErrUsuarioNoRegistrado
}

func TestCrearUnirYNotificacion(t *testing.T) {
	usuarios := usuariosFalsos{nombres: map[string]string{"ana": "Ana", "luis": "Luis"}}
	f := Nueva(nuevoRepo(), usuarios)

	sala, err := f.Crear(context.Background(), " Parcial ", "ana")
	if err != nil {
		t.Fatal(err)
	}
	if sala.Creador != "Ana" || !sala.Unido || !sala.Notificar || sala.Miembros != 1 {
		t.Fatalf("sala inesperada: %+v", sala)
	}

	unida, err := f.Unir(context.Background(), sala.ID, "Luis")
	if err != nil {
		t.Fatal(err)
	}
	if unida.Miembros != 2 {
		t.Fatalf("miembros = %d", unida.Miembros)
	}

	apagada, err := f.Notificar(context.Background(), sala.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if apagada.Notificar {
		t.Fatal("la notificación debía quedar apagada")
	}
}

func TestUsuarioInexistente(t *testing.T) {
	f := Nueva(nuevoRepo(), usuariosFalsos{nombres: map[string]string{}})
	_, err := f.Crear(context.Background(), "Sala", "nadie")
	if !errors.Is(err, modelo.ErrUsuarioNoRegistrado) {
		t.Fatalf("se obtuvo %v", err)
	}
}

func TestNombreCorto(t *testing.T) {
	f := Nueva(nuevoRepo(), usuariosFalsos{nombres: map[string]string{"ana": "Ana"}})
	_, err := f.Crear(context.Background(), " A ", "ana")
	var val *modelo.ErrValidacion
	if !errors.As(err, &val) {
		t.Fatalf("se obtuvo %v", err)
	}
}

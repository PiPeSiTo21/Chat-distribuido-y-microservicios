package fachada

import (
	"context"
	"strings"
	"unicode/utf8"

	"unichat/ms-salas/cliente"
	"unichat/ms-salas/dto"
	"unichat/ms-salas/modelo"
	"unichat/ms-salas/repositorio"
)

// Fachada aplica las reglas de salas y membresía.
type Fachada struct {
	repo     repositorio.Repositorio
	usuarios cliente.Usuarios
}

// Nueva crea la fachada.
func Nueva(repo repositorio.Repositorio, usuarios cliente.Usuarios) *Fachada {
	return &Fachada{repo: repo, usuarios: usuarios}
}

// Crear abre una sala y deja al creador como miembro. La notificación a
// Telegram queda activa: así la demostración no depende de un paso extra.
func (f *Fachada) Crear(ctx context.Context, nombre, creador string) (dto.Sala, error) {
	limpio, err := normalizarSala(nombre)
	if err != nil {
		return dto.Sala{}, err
	}
	quien, err := f.usuarios.Buscar(ctx, creador)
	if err != nil {
		return dto.Sala{}, err
	}
	s, err := f.repo.Crear(ctx, limpio, quien)
	if err != nil {
		return dto.Sala{}, err
	}
	s.Unido = true
	return aDTO(s), nil
}

// Listar devuelve las salas. Si usuario no está vacío, marca en cuáles está.
func (f *Fachada) Listar(ctx context.Context, usuario string) ([]dto.Sala, error) {
	quien := ""
	if strings.TrimSpace(usuario) != "" {
		var err error
		quien, err = f.usuarios.Buscar(ctx, usuario)
		if err != nil {
			return nil, err
		}
	}
	lista, err := f.repo.Listar(ctx, quien)
	if err != nil {
		return nil, err
	}
	out := make([]dto.Sala, len(lista))
	for i, s := range lista {
		out[i] = aDTO(s)
	}
	if out == nil {
		out = []dto.Sala{}
	}
	return out, nil
}

// Obtener devuelve una sala con la lista de miembros.
func (f *Fachada) Obtener(ctx context.Context, id int64) (dto.Sala, error) {
	if id <= 0 {
		return dto.Sala{}, modelo.Validacion("id", "debe ser positivo")
	}
	s, err := f.repo.Obtener(ctx, id)
	if err != nil {
		return dto.Sala{}, err
	}
	return aDTO(s), nil
}

// Unir agrega un usuario ya registrado. Si ya estaba, no es un error.
func (f *Fachada) Unir(ctx context.Context, id int64, usuario string) (dto.Sala, error) {
	if id <= 0 {
		return dto.Sala{}, modelo.Validacion("id", "debe ser positivo")
	}
	quien, err := f.usuarios.Buscar(ctx, usuario)
	if err != nil {
		return dto.Sala{}, err
	}
	s, err := f.repo.Unir(ctx, id, quien)
	if err != nil {
		return dto.Sala{}, err
	}
	s.Unido = contiene(s.Miembros, quien)
	return aDTO(s), nil
}

// Notificar enciende o apaga el reenvío a Telegram de esa sala.
func (f *Fachada) Notificar(ctx context.Context, id int64, activa bool) (dto.Sala, error) {
	if id <= 0 {
		return dto.Sala{}, modelo.Validacion("id", "debe ser positivo")
	}
	s, err := f.repo.Notificar(ctx, id, activa)
	if err != nil {
		return dto.Sala{}, err
	}
	return aDTO(s), nil
}

func normalizarSala(nombre string) (string, error) {
	limpio := strings.TrimSpace(nombre)
	n := utf8.RuneCountInString(limpio)
	if n < 2 || n > 40 {
		return "", modelo.Validacion("nombre", "debe tener entre 2 y 40 caracteres")
	}
	return limpio, nil
}

func contiene(lista []string, nombre string) bool {
	for _, m := range lista {
		if m == nombre {
			return true
		}
	}
	return false
}

func aDTO(s modelo.Sala) dto.Sala {
	n := s.Conteo
	if len(s.Miembros) > 0 {
		n = len(s.Miembros)
	}
	var nombres []string
	if len(s.Miembros) > 0 {
		nombres = s.Miembros
	}
	return dto.Sala{
		ID: s.ID, Nombre: s.Nombre, Creador: s.Creador, Notificar: s.Notificar,
		Miembros: n, Nombres: nombres, Unido: s.Unido, CreadoEn: s.CreadoEn,
	}
}

// Package fachada valida el registro de usuarios.
// El controlador solo habla con la fachada; la fachada solo habla con el repositorio.
package fachada

import (
	"context"
	"strings"
	"unicode"

	"unichat/ms-usuarios/dto"
	"unichat/ms-usuarios/modelo"
	"unichat/ms-usuarios/repositorio"
)

// Fachada concentra las reglas de ms-usuarios.
type Fachada struct {
	repo repositorio.Repositorio
}

// Nueva crea la fachada.
func Nueva(repo repositorio.Repositorio) *Fachada { return &Fachada{repo: repo} }

// Registrar crea un usuario. Un nombre repetido (sin importar mayúsculas) devuelve ErrDuplicado.
func (f *Fachada) Registrar(ctx context.Context, nombre string) (dto.Usuario, error) {
	limpio, err := normalizar(nombre)
	if err != nil {
		return dto.Usuario{}, err
	}
	u, err := f.repo.Crear(ctx, limpio)
	if err != nil {
		return dto.Usuario{}, err
	}
	return aDTO(u), nil
}

// Obtener busca un usuario por nombre.
func (f *Fachada) Obtener(ctx context.Context, nombre string) (dto.Usuario, error) {
	limpio, err := normalizar(nombre)
	if err != nil {
		return dto.Usuario{}, err
	}
	u, err := f.repo.Obtener(ctx, limpio)
	if err != nil {
		return dto.Usuario{}, err
	}
	return aDTO(u), nil
}

func normalizar(nombre string) (string, error) {
	limpio := strings.TrimSpace(nombre)
	if len([]rune(limpio)) < 2 || len([]rune(limpio)) > 20 {
		return "", modelo.Validacion("nombre", "debe tener entre 2 y 20 caracteres")
	}
	for _, r := range limpio {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			continue
		}
		return "", modelo.Validacion("nombre", "solo letras, números, _ y -")
	}
	return limpio, nil
}

func aDTO(u modelo.Usuario) dto.Usuario {
	return dto.Usuario{ID: u.ID, Nombre: u.Nombre, CreadoEn: u.CreadoEn}
}

// Package cliente consulta ms-usuarios a través de Consul.
package cliente

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"unichat/interno/httpcli"
	"unichat/ms-salas/modelo"
)

// Usuarios resuelve el nombre canónico de una persona registrada.
type Usuarios interface {
	Buscar(ctx context.Context, nombre string) (string, error)
}

// HTTPUsuarios llama a ms-usuarios balanceando entre sus réplicas.
type HTTPUsuarios struct {
	cli *httpcli.Cliente
}

// NuevoHTTP crea el cliente.
func NuevoHTTP(cli *httpcli.Cliente) *HTTPUsuarios { return &HTTPUsuarios{cli: cli} }

type respuesta struct {
	Nombre string `json:"nombre"`
}

// Buscar devuelve el nombre tal como quedó guardado, o ErrUsuarioNoRegistrado.
func (h *HTTPUsuarios) Buscar(ctx context.Context, nombre string) (string, error) {
	res, err := h.cli.Hacer(ctx, http.MethodGet, "/usuarios/"+url.PathEscape(nombre), nil)
	if err != nil {
		return "", err
	}
	if res.Estado == http.StatusNotFound {
		return "", modelo.ErrUsuarioNoRegistrado
	}
	if res.Estado != http.StatusOK {
		return "", fmt.Errorf("ms-usuarios respondió %d: %s", res.Estado, string(res.Cuerpo))
	}
	var u respuesta
	if err := json.Unmarshal(res.Cuerpo, &u); err != nil || u.Nombre == "" {
		return "", fmt.Errorf("respuesta de ms-usuarios ilegible")
	}
	return u.Nombre, nil
}

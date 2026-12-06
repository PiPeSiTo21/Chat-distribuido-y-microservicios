package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"unichat/interno/httpcli"
	"unichat/interno/web"
)

// usuariosRemotos confirma, vía Consul, que el nombre del handshake existe.
type usuariosRemotos struct{ cli *httpcli.Cliente }

func (u usuariosRemotos) Buscar(ctx context.Context, nombre string) (string, error) {
	res, err := u.cli.Hacer(ctx, http.MethodGet, "/usuarios/"+url.PathEscape(nombre), nil)
	if err != nil {
		return "", err
	}
	if res.Estado == http.StatusNotFound {
		return "", fmt.Errorf("usuario no registrado")
	}
	if res.Estado != http.StatusOK {
		return "", fmt.Errorf("ms-usuarios respondió %d", res.Estado)
	}
	var cuerpo struct {
		Nombre string `json:"nombre"`
	}
	if err := json.Unmarshal(res.Cuerpo, &cuerpo); err != nil || cuerpo.Nombre == "" {
		return "", fmt.Errorf("respuesta de ms-usuarios ilegible")
	}
	return cuerpo.Nombre, nil
}

// salaRemota es lo que el chat necesita para aceptar a alguien en una sala.
type salaRemota struct {
	ID        int64
	Nombre    string
	Miembros  []string
	Notificar bool
}

func (s salaRemota) tiene(usuario string) bool {
	for _, m := range s.Miembros {
		if m == usuario {
			return true
		}
	}
	return false
}

type salasRemotas struct{ cli *httpcli.Cliente }

func (s salasRemotas) Obtener(ctx context.Context, id int64) (salaRemota, error) {
	res, err := s.cli.Hacer(ctx, http.MethodGet, fmt.Sprintf("/salas/%d", id), nil)
	if err != nil {
		return salaRemota{}, err
	}
	if res.Estado == http.StatusNotFound {
		return salaRemota{}, fmt.Errorf("sala no encontrada")
	}
	if res.Estado != http.StatusOK {
		return salaRemota{}, fmt.Errorf("ms-salas respondió %d", res.Estado)
	}
	var cuerpo struct {
		ID        int64    `json:"id"`
		Nombre    string   `json:"nombre"`
		Nombres   []string `json:"nombres"`
		Notificar bool     `json:"notificar"`
	}
	if err := json.Unmarshal(res.Cuerpo, &cuerpo); err != nil {
		return salaRemota{}, err
	}
	return salaRemota{ID: cuerpo.ID, Nombre: cuerpo.Nombre, Miembros: cuerpo.Nombres, Notificar: cuerpo.Notificar}, nil
}

// arrancarBalanceadores observa Consul hasta que ctx se cancele.
func arrancarBalanceadores(ctx context.Context, addr string) (usuariosRemotos, salasRemotas) {
	cli := nuevoConsul(addr)
	bu := nuevoBalanceador(cli, web.Env("USUARIOS_SERVICE", "ms-usuarios"))
	bs := nuevoBalanceador(cli, web.Env("SALAS_SERVICE", "ms-salas"))
	go bu.Observar(ctx)
	go bs.Observar(ctx)
	return usuariosRemotos{cli: httpcli.Nuevo("ms-usuarios", bu)}, salasRemotas{cli: httpcli.Nuevo("ms-salas", bs)}
}

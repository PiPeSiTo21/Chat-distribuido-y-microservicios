// Package httpcli llama a otro microservicio eligiendo la réplica con Consul.
package httpcli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"unichat/interno/consul"
)

// Cliente balancea llamadas HTTP hacia un servicio registrado en Consul.
type Cliente struct {
	Nombre      string
	Balanceador *consul.Balanceador
	http        *http.Client
}

// Nuevo crea el cliente. El balanceador ya debe estar observando Consul.
func Nuevo(nombre string, b *consul.Balanceador) *Cliente {
	return &Cliente{
		Nombre:      nombre,
		Balanceador: b,
		http:        &http.Client{Timeout: 4 * time.Second},
	}
}

// Resultado es la respuesta ya leída.
type Resultado struct {
	Estado    int
	Instancia string
	Cuerpo    []byte
}

// Hacer llama a ruta (empieza por /) en alguna réplica sana.
// Reintenta una vez con otra réplica si la conexión falla: así, al detener
// una réplica, la petición siguiente no queda en error durante la ventana
// en la que Consul todavía no la marcó como caída.
func (c *Cliente) Hacer(ctx context.Context, metodo, ruta string, cuerpo any) (Resultado, error) {
	var body []byte
	var err error
	if cuerpo != nil {
		body, err = json.Marshal(cuerpo)
		if err != nil {
			return Resultado{}, err
		}
	}

	var ultimo error
	for intento := 1; intento <= 2; intento++ {
		dest, err := c.Balanceador.Siguiente()
		if err != nil {
			ultimo = err
			time.Sleep(200 * time.Millisecond)
			continue
		}
		var reader io.Reader
		if body != nil {
			reader = strings.NewReader(string(body))
		}
		req, err := http.NewRequestWithContext(ctx, metodo, dest.URL+ruta, reader)
		if err != nil {
			return Resultado{}, err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			ultimo = fmt.Errorf("%s (%s): %w", c.Nombre, dest.ID, err)
			continue
		}
		datos, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		return Resultado{Estado: resp.StatusCode, Instancia: dest.ID, Cuerpo: datos}, nil
	}
	return Resultado{}, ultimo
}

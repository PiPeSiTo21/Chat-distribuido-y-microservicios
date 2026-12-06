package controlador

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"unichat/interno/web"
	"unichat/ms-historial/fachada"
	"unichat/ms-historial/modelo"
)

// Controlador atiende /historial.
type Controlador struct{ fachada *fachada.Fachada }

// Nuevo crea el controlador.
func Nuevo(f *fachada.Fachada) *Controlador { return &Controlador{fachada: f} }

// Registrar asocia las rutas.
func (c *Controlador) Registrar(mux *http.ServeMux) {
	mux.HandleFunc("GET /historial/salas/{id}", c.consultar)
}

func (c *Controlador) consultar(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		web.Error(w, http.StatusBadRequest, "id: debe ser numérico")
		return
	}
	pagina, _ := strconv.Atoi(r.URL.Query().Get("pagina"))
	tamano, _ := strconv.Atoi(r.URL.Query().Get("tamano"))
	res, err := c.fachada.Consultar(r.Context(), id, pagina, tamano)
	if err != nil {
		var val *modelo.ErrValidacion
		if errors.As(err, &val) {
			web.Error(w, http.StatusBadRequest, val.Error())
			return
		}
		log.Printf("[HISTORIAL] error: %v", err)
		web.Error(w, http.StatusInternalServerError, "no se pudo consultar el historial")
		return
	}
	web.JSON(w, http.StatusOK, res)
}

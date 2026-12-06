// Package controlador traduce HTTP a la fachada de ms-usuarios.
package controlador

import (
	"errors"
	"log"
	"net/http"

	"unichat/interno/web"
	"unichat/ms-usuarios/dto"
	"unichat/ms-usuarios/fachada"
	"unichat/ms-usuarios/modelo"
)

// Controlador atiende /usuarios.
type Controlador struct {
	fachada   *fachada.Fachada
	instancia string
	servicio  string
}

// Nuevo crea el controlador. instancia es el hostname de esta réplica.
func Nuevo(f *fachada.Fachada, servicio, instancia string) *Controlador {
	return &Controlador{fachada: f, instancia: instancia, servicio: servicio}
}

// Registrar asocia las rutas. /usuarios/instancia va antes del comodín
// porque el mux de Go elige el patrón literal.
func (c *Controlador) Registrar(mux *http.ServeMux) {
	mux.HandleFunc("POST /usuarios", c.crear)
	mux.HandleFunc("GET /usuarios/instancia", c.quienSoy)
	mux.HandleFunc("GET /usuarios/{nombre}", c.obtener)
}

func (c *Controlador) crear(w http.ResponseWriter, r *http.Request) {
	var req dto.CrearUsuario
	if err := web.LeerJSON(r, &req); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := c.fachada.Registrar(r.Context(), req.Nombre)
	if err != nil {
		responder(w, err)
		return
	}
	u.Instancia = c.instancia
	log.Printf("[USUARIOS] registrado %q en %s", u.Nombre, c.instancia)
	web.JSON(w, http.StatusCreated, u)
}

func (c *Controlador) obtener(w http.ResponseWriter, r *http.Request) {
	u, err := c.fachada.Obtener(r.Context(), r.PathValue("nombre"))
	if err != nil {
		responder(w, err)
		return
	}
	u.Instancia = c.instancia
	web.JSON(w, http.StatusOK, u)
}

// quienSoy devuelve el nombre de la réplica. Repetir esta ruta a través
// del gateway muestra que responden réplicas distintas.
func (c *Controlador) quienSoy(w http.ResponseWriter, r *http.Request) {
	log.Printf("[USUARIOS] quien-soy atendido por %s", c.instancia)
	web.JSON(w, http.StatusOK, dto.Replica{Servicio: c.servicio, Instancia: c.instancia})
}

func responder(w http.ResponseWriter, err error) {
	var val *modelo.ErrValidacion
	switch {
	case errors.As(err, &val):
		web.Error(w, http.StatusBadRequest, val.Error())
	case errors.Is(err, modelo.ErrDuplicado):
		web.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, modelo.ErrNoEncontrado):
		web.Error(w, http.StatusNotFound, err.Error())
	default:
		log.Printf("[USUARIOS] error: %v", err)
		web.Error(w, http.StatusInternalServerError, "error interno")
	}
}

package controlador

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"unichat/interno/web"
	"unichat/ms-salas/dto"
	"unichat/ms-salas/fachada"
	"unichat/ms-salas/modelo"
)

// Controlador atiende /salas.
type Controlador struct {
	fachada   *fachada.Fachada
	instancia string
}

// Nuevo crea el controlador.
func Nuevo(f *fachada.Fachada, instancia string) *Controlador {
	return &Controlador{fachada: f, instancia: instancia}
}

// Registrar asocia las rutas.
func (c *Controlador) Registrar(mux *http.ServeMux) {
	mux.HandleFunc("POST /salas", c.crear)
	mux.HandleFunc("GET /salas", c.listar)
	mux.HandleFunc("GET /salas/{id}", c.obtener)
	mux.HandleFunc("POST /salas/{id}/miembros", c.unir)
	mux.HandleFunc("PATCH /salas/{id}/notificacion", c.notificar)
}

func (c *Controlador) crear(w http.ResponseWriter, r *http.Request) {
	var req dto.CrearSala
	if err := web.LeerJSON(r, &req); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	sala, err := c.fachada.Crear(r.Context(), req.Nombre, req.Creador)
	if err != nil {
		responder(w, err)
		return
	}
	log.Printf("[SALAS] %s creó la sala %d %q (notificar=%v) en %s", sala.Creador, sala.ID, sala.Nombre, sala.Notificar, c.instancia)
	web.JSON(w, http.StatusCreated, sala)
}

func (c *Controlador) listar(w http.ResponseWriter, r *http.Request) {
	lista, err := c.fachada.Listar(r.Context(), r.URL.Query().Get("usuario"))
	if err != nil {
		responder(w, err)
		return
	}
	web.JSON(w, http.StatusOK, lista)
}

func (c *Controlador) obtener(w http.ResponseWriter, r *http.Request) {
	id, ok := idDeRuta(w, r)
	if !ok {
		return
	}
	sala, err := c.fachada.Obtener(r.Context(), id)
	if err != nil {
		responder(w, err)
		return
	}
	web.JSON(w, http.StatusOK, sala)
}

func (c *Controlador) unir(w http.ResponseWriter, r *http.Request) {
	id, ok := idDeRuta(w, r)
	if !ok {
		return
	}
	var req dto.Unirse
	if err := web.LeerJSON(r, &req); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	sala, err := c.fachada.Unir(r.Context(), id, req.Usuario)
	if err != nil {
		responder(w, err)
		return
	}
	log.Printf("[SALAS] %s se unió a la sala %d en %s", req.Usuario, id, c.instancia)
	web.JSON(w, http.StatusOK, sala)
}

func (c *Controlador) notificar(w http.ResponseWriter, r *http.Request) {
	id, ok := idDeRuta(w, r)
	if !ok {
		return
	}
	var req dto.Notificacion
	if err := web.LeerJSON(r, &req); err != nil {
		web.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	sala, err := c.fachada.Notificar(r.Context(), id, req.Notificar)
	if err != nil {
		responder(w, err)
		return
	}
	log.Printf("[SALAS] sala %d notificar=%v", id, sala.Notificar)
	web.JSON(w, http.StatusOK, sala)
}

func idDeRuta(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		web.Error(w, http.StatusBadRequest, "id: debe ser numérico")
		return 0, false
	}
	return id, true
}

func responder(w http.ResponseWriter, err error) {
	var val *modelo.ErrValidacion
	switch {
	case errors.As(err, &val):
		web.Error(w, http.StatusBadRequest, val.Error())
	case errors.Is(err, modelo.ErrDuplicada):
		web.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, modelo.ErrNoEncontrada), errors.Is(err, modelo.ErrUsuarioNoRegistrado):
		web.Error(w, http.StatusNotFound, err.Error())
	default:
		log.Printf("[SALAS] error: %v", err)
		web.Error(w, http.StatusBadGateway, "no se pudo completar la operación")
	}
}

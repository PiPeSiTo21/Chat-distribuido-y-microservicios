package repositorio

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"unichat/interno/evento"
	"unichat/ms-historial/modelo"
)

// Repositorio persiste el historial.
type Repositorio interface {
	Guardar(ctx context.Context, ev evento.Evento) error
	Listar(ctx context.Context, salaID int64, limite, offset int) ([]modelo.Mensaje, int, error)
}

// Postgres implementa Repositorio.
type Postgres struct{ pool *pgxpool.Pool }

// NuevoPostgres crea el repositorio.
func NuevoPostgres(pool *pgxpool.Pool) *Postgres { return &Postgres{pool: pool} }

// Migrar crea la tabla de mensajes de esta base.
func Migrar(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS mensajes (
			id          BIGSERIAL PRIMARY KEY,
			event_id    TEXT NOT NULL UNIQUE,
			sala_id     BIGINT NOT NULL,
			sala_nombre TEXT NOT NULL,
			usuario     TEXT NOT NULL,
			texto       TEXT NOT NULL,
			instancia   TEXT NOT NULL,
			creado_en   TIMESTAMPTZ NOT NULL
		)`)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `
		CREATE INDEX IF NOT EXISTS mensajes_sala_id ON mensajes (sala_id, id DESC)`)
	return err
}

// Guardar inserta el evento. Si el eventId ya existe, no hace nada: el
// consumidor puede confirmar el mensaje sin duplicar el historial.
func (p *Postgres) Guardar(ctx context.Context, ev evento.Evento) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO mensajes (event_id, sala_id, sala_nombre, usuario, texto, instancia, creado_en)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (event_id) DO NOTHING`,
		ev.EventID, ev.SalaID, ev.SalaNombre, ev.Usuario, ev.Texto, ev.Instancia, ev.Fecha)
	return err
}

// Listar devuelve una página en orden cronológico y el total de la sala.
func (p *Postgres) Listar(ctx context.Context, salaID int64, limite, offset int) ([]modelo.Mensaje, int, error) {
	var total int
	if err := p.pool.QueryRow(ctx, `SELECT COUNT(*) FROM mensajes WHERE sala_id = $1`, salaID).Scan(&total); err != nil {
		return nil, 0, err
	}
	filas, err := p.pool.Query(ctx, `
		SELECT id, event_id, sala_id, sala_nombre, usuario, texto, instancia, creado_en
		FROM mensajes
		WHERE sala_id = $1
		ORDER BY id DESC
		LIMIT $2 OFFSET $3`, salaID, limite, offset)
	if err != nil {
		return nil, 0, err
	}
	defer filas.Close()

	var desc []modelo.Mensaje
	for filas.Next() {
		var m modelo.Mensaje
		if err := filas.Scan(&m.ID, &m.EventID, &m.SalaID, &m.SalaNombre, &m.Usuario, &m.Texto, &m.Instancia, &m.Fecha); err != nil {
			return nil, 0, err
		}
		desc = append(desc, m)
	}
	if err := filas.Err(); err != nil {
		return nil, 0, err
	}
	// La página se pidió de la más nueva a la más vieja; la devolvemos al revés
	// para que la vista la pinte de arriba hacia abajo.
	for i, j := 0, len(desc)-1; i < j; i, j = i+1, j-1 {
		desc[i], desc[j] = desc[j], desc[i]
	}
	if desc == nil {
		desc = []modelo.Mensaje{}
	}
	return desc, total, nil
}

// Existe ayuda a las pruebas a distinguir un conflicto silencioso.
func (p *Postgres) Existe(ctx context.Context, eventID string) (bool, error) {
	var id int64
	err := p.pool.QueryRow(ctx, `SELECT id FROM mensajes WHERE event_id = $1`, eventID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

package repositorio

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"unichat/ms-salas/modelo"
)

// Repositorio persiste salas y su membresía.
type Repositorio interface {
	Crear(ctx context.Context, nombre, creador string) (modelo.Sala, error)
	Listar(ctx context.Context, usuario string) ([]modelo.Sala, error)
	Obtener(ctx context.Context, id int64) (modelo.Sala, error)
	Unir(ctx context.Context, id int64, usuario string) (modelo.Sala, error)
	Notificar(ctx context.Context, id int64, activa bool) (modelo.Sala, error)
}

// Postgres implementa Repositorio.
type Postgres struct{ pool *pgxpool.Pool }

// NuevoPostgres crea el repositorio.
func NuevoPostgres(pool *pgxpool.Pool) *Postgres { return &Postgres{pool: pool} }

// Migrar crea las tablas de esta base (no las comparte con otros servicios).
func Migrar(ctx context.Context, pool *pgxpool.Pool) error {
	sentencias := []string{
		`CREATE TABLE IF NOT EXISTS salas (
			id         BIGSERIAL PRIMARY KEY,
			nombre     TEXT NOT NULL,
			creador    TEXT NOT NULL,
			notificar  BOOLEAN NOT NULL DEFAULT TRUE,
			creado_en  TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS salas_nombre_lower ON salas (LOWER(nombre))`,
		`CREATE TABLE IF NOT EXISTS miembros (
			sala_id   BIGINT NOT NULL REFERENCES salas(id),
			usuario   TEXT NOT NULL,
			unido_en  TIMESTAMPTZ NOT NULL DEFAULT now(),
			PRIMARY KEY (sala_id, usuario)
		)`,
	}
	for _, sql := range sentencias {
		if _, err := pool.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) Crear(ctx context.Context, nombre, creador string) (modelo.Sala, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return modelo.Sala{}, err
	}
	defer tx.Rollback(ctx)

	var s modelo.Sala
	err = tx.QueryRow(ctx, `
		INSERT INTO salas (nombre, creador) VALUES ($1, $2)
		RETURNING id, nombre, creador, notificar, creado_en`, nombre, creador).
		Scan(&s.ID, &s.Nombre, &s.Creador, &s.Notificar, &s.CreadoEn)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return modelo.Sala{}, modelo.ErrDuplicada
		}
		return modelo.Sala{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO miembros (sala_id, usuario) VALUES ($1, $2)`, s.ID, creador); err != nil {
		return modelo.Sala{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return modelo.Sala{}, err
	}
	s.Miembros = []string{creador}
	s.Conteo = 1
	s.Unido = true
	return s, nil
}

func (p *Postgres) Listar(ctx context.Context, usuario string) ([]modelo.Sala, error) {
	filas, err := p.pool.Query(ctx, `
		SELECT s.id, s.nombre, s.creador, s.notificar, s.creado_en,
		       (SELECT COUNT(*) FROM miembros m WHERE m.sala_id = s.id),
		       EXISTS(SELECT 1 FROM miembros m WHERE m.sala_id = s.id AND m.usuario = $1)
		FROM salas s
		ORDER BY s.id`, usuario)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var lista []modelo.Sala
	for filas.Next() {
		var s modelo.Sala
		if err := filas.Scan(&s.ID, &s.Nombre, &s.Creador, &s.Notificar, &s.CreadoEn, &s.Conteo, &s.Unido); err != nil {
			return nil, err
		}
		lista = append(lista, s)
	}
	return lista, filas.Err()
}

func (p *Postgres) Obtener(ctx context.Context, id int64) (modelo.Sala, error) {
	var s modelo.Sala
	err := p.pool.QueryRow(ctx, `
		SELECT id, nombre, creador, notificar, creado_en FROM salas WHERE id = $1`, id).
		Scan(&s.ID, &s.Nombre, &s.Creador, &s.Notificar, &s.CreadoEn)
	if errors.Is(err, pgx.ErrNoRows) {
		return modelo.Sala{}, modelo.ErrNoEncontrada
	}
	if err != nil {
		return modelo.Sala{}, err
	}
	nombres, err := p.nombres(ctx, id)
	if err != nil {
		return modelo.Sala{}, err
	}
	s.Miembros = nombres
	s.Conteo = len(nombres)
	return s, nil
}

func (p *Postgres) Unir(ctx context.Context, id int64, usuario string) (modelo.Sala, error) {
	tag, err := p.pool.Exec(ctx, `
		INSERT INTO miembros (sala_id, usuario)
		SELECT $1, $2
		WHERE EXISTS (SELECT 1 FROM salas WHERE id = $1)
		ON CONFLICT DO NOTHING`, id, usuario)
	if err != nil {
		return modelo.Sala{}, err
	}
	if tag.RowsAffected() == 0 {
		// O ya era miembro, o la sala no existe.
		if _, err := p.Obtener(ctx, id); err != nil {
			return modelo.Sala{}, err
		}
	}
	return p.Obtener(ctx, id)
}

func (p *Postgres) Notificar(ctx context.Context, id int64, activa bool) (modelo.Sala, error) {
	tag, err := p.pool.Exec(ctx, `UPDATE salas SET notificar = $2 WHERE id = $1`, id, activa)
	if err != nil {
		return modelo.Sala{}, err
	}
	if tag.RowsAffected() == 0 {
		return modelo.Sala{}, modelo.ErrNoEncontrada
	}
	return p.Obtener(ctx, id)
}

func (p *Postgres) nombres(ctx context.Context, id int64) ([]string, error) {
	filas, err := p.pool.Query(ctx, `SELECT usuario FROM miembros WHERE sala_id = $1 ORDER BY unido_en, usuario`, id)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	var nombres []string
	for filas.Next() {
		var n string
		if err := filas.Scan(&n); err != nil {
			return nil, err
		}
		nombres = append(nombres, n)
	}
	if nombres == nil {
		nombres = []string{}
	}
	return nombres, filas.Err()
}

// Package repositorio es la única capa de ms-usuarios que habla SQL.
package repositorio

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"unichat/ms-usuarios/modelo"
)

// Repositorio persiste usuarios.
type Repositorio interface {
	Crear(ctx context.Context, nombre string) (modelo.Usuario, error)
	Obtener(ctx context.Context, nombre string) (modelo.Usuario, error)
}

// Postgres implementa Repositorio sobre PostgreSQL.
type Postgres struct {
	pool *pgxpool.Pool
}

// NuevoPostgres crea el repositorio.
func NuevoPostgres(pool *pgxpool.Pool) *Postgres { return &Postgres{pool: pool} }

// Migrar crea la tabla si no existe. Cada microservicio tiene su propia base.
func Migrar(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS usuarios (
			id         BIGSERIAL PRIMARY KEY,
			nombre     TEXT NOT NULL,
			creado_en  TIMESTAMPTZ NOT NULL DEFAULT now()
		)`)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `
		CREATE UNIQUE INDEX IF NOT EXISTS usuarios_nombre_lower
		ON usuarios (LOWER(nombre))`)
	return err
}

func (p *Postgres) Crear(ctx context.Context, nombre string) (modelo.Usuario, error) {
	var u modelo.Usuario
	err := p.pool.QueryRow(ctx, `
		INSERT INTO usuarios (nombre) VALUES ($1)
		RETURNING id, nombre, creado_en`, nombre).Scan(&u.ID, &u.Nombre, &u.CreadoEn)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return modelo.Usuario{}, modelo.ErrDuplicado
		}
		return modelo.Usuario{}, err
	}
	return u, nil
}

func (p *Postgres) Obtener(ctx context.Context, nombre string) (modelo.Usuario, error) {
	var u modelo.Usuario
	err := p.pool.QueryRow(ctx, `
		SELECT id, nombre, creado_en FROM usuarios
		WHERE LOWER(nombre) = LOWER($1)`, nombre).Scan(&u.ID, &u.Nombre, &u.CreadoEn)
	if errors.Is(err, pgx.ErrNoRows) {
		return modelo.Usuario{}, modelo.ErrNoEncontrado
	}
	if err != nil {
		return modelo.Usuario{}, err
	}
	return u, nil
}

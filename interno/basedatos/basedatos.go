// Package basedatos abre un pool de PostgreSQL y reintenta mientras
// el contenedor de la base termina de arrancar.
package basedatos

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Conectar abre un pool y reintenta hasta que la base responda.
func Conectar(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL inválida: %w", err)
	}
	cfg.MaxConns = maxConns

	var ultimo error
	for intento := 1; intento <= 30; intento++ {
		pool, err := pgxpool.NewWithConfig(ctx, cfg)
		if err == nil {
			pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			err = pool.Ping(pingCtx)
			cancel()
			if err == nil {
				return pool, nil
			}
			pool.Close()
		}
		ultimo = err
		log.Printf("base de datos no disponible (intento %d/30): %v", intento, err)
		time.Sleep(time.Second)
	}
	return nil, fmt.Errorf("no se pudo conectar a la base de datos: %w", ultimo)
}

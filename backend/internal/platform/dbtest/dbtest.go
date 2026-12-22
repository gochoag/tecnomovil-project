// Package dbtest prueba contra el PostgreSQL migrado sin dejar datos.
package dbtest

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Uno por paquete: en Windows, conectar con el PostgreSQL de Docker tarda un segundo.
var shared = sync.OnceValues(func() (*pgxpool.Pool, error) {
	return pgxpool.New(context.Background(), os.Getenv("DATABASE_URL"))
})

// Pool da varias conexiones con el rol de la API, para probar concurrencia. No revierte nada: quien lo usa
// borra lo que creó.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("sin DATABASE_URL: ejecuta task check:backend")
	}
	pool, err := shared()
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

// Begin abre una transacción con el rol de la API y la revierte al terminar la prueba.
func Begin(t *testing.T) pgx.Tx {
	t.Helper()
	tx, err := Pool(t).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// El contexto de la prueba ya está cancelado cuando corre Cleanup.
	t.Cleanup(func() { tx.Rollback(context.Background()) })
	return tx
}

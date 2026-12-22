// Package dbtest prueba contra el PostgreSQL migrado sin dejar datos.
package dbtest

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Begin abre una transacción con el rol de la API y la revierte al terminar la prueba.
func Begin(t *testing.T) pgx.Tx {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("sin DATABASE_URL: ejecuta task check:backend")
	}
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	// El contexto de la prueba ya está cancelado cuando corre Cleanup. Cerrar la conexión revierte.
	t.Cleanup(func() { conn.Close(context.Background()) })
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

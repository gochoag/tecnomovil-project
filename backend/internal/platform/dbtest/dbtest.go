// Package dbtest prueba contra el PostgreSQL migrado sin dejar datos.
package dbtest

import (
	"context"
	"encoding/base64"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
)

// SecretHash es la huella de una clave o un PIN de prueba, con parámetros baratos. Cada huella lleva los suyos,
// así que comprobarla también es rápido.
func SecretHash(secret string) string {
	b64, salt := base64.RawStdEncoding, []byte("0123456789abcdef")
	return "$argon2id$v=19$m=64,t=1,p=2$" + b64.EncodeToString(salt) + "$" + b64.EncodeToString(argon2.IDKey([]byte(secret), salt, 1, 64, 2, 32))
}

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

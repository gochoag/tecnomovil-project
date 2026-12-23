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
	cfg, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return nil, err
	}
	// Una operación que se espera a sí misma falla, en lugar de agotar el tiempo de go test sin borrar lo creado.
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "5s"
	return pgxpool.NewWithConfig(context.Background(), cfg)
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

// InitialRoles deja en la transacción los puestos iniciales como nacen: en la base de desarrollo, quien prueba la
// aplicación pudo cambiarlos.
func InitialRoles(t *testing.T, tx pgx.Tx) {
	t.Helper()
	for _, sql := range []string{
		"UPDATE roles SET is_active = true WHERE code IN ('cashier', 'seller')",
		"DELETE FROM role_permissions WHERE role_id IN (SELECT id FROM roles WHERE code IN ('cashier', 'seller'))",
		"INSERT INTO role_permissions (role_id, permission_code) SELECT id, unnest(ARRAY['device.revoke', 'catalog.edit']) FROM roles WHERE code = 'cashier'",
	} {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
}

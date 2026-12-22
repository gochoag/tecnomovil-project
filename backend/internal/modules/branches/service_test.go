package branches

import (
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Usa la base migrada de DATABASE_URL con el rol de la API. No deja datos: la transacción se revierte.
func TestList(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("sin DATABASE_URL: ejecuta task check:backend")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "INSERT INTO branches (name) VALUES ('Prueba Norte')"); err != nil {
		t.Fatal(err)
	}
	list, err := New(pool).Bind(tx).List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range list {
		found = found || b.Name == "Prueba Norte" && b.PublicID.Version() == 4
	}
	if !found {
		t.Errorf("List() = %v, falta la sucursal insertada con UUID v4", list)
	}

	// El rol de la API no puede modificar el esquema.
	var pgErr *pgconn.PgError
	if _, err := tx.Exec(ctx, "CREATE TABLE no_permitida (id int)"); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Errorf("CREATE TABLE con el rol de la API: %v, se esperaba permiso denegado", err)
	}
}

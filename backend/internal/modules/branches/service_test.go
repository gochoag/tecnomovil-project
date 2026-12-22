package branches

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

func TestList(t *testing.T) {
	ctx := t.Context()
	tx := dbtest.Begin(t)

	if _, err := tx.Exec(ctx, "INSERT INTO branches (name) VALUES ('Prueba Norte')"); err != nil {
		t.Fatal(err)
	}
	list, err := New(nil).Bind(tx).List(ctx)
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

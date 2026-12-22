package branches

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

func ptr[T any](v T) *T { return &v }

func TestCreateAndUpdate(t *testing.T) {
	tx := dbtest.Begin(t)
	s := New(nil).Bind(tx)
	centro, err := s.Create(t.Context(), "  Prueba   Centro ")
	if err != nil {
		t.Fatal(err)
	}
	if centro.Name != "Prueba Centro" || !centro.IsActive || centro.PublicID.Version() != 4 {
		t.Errorf("sucursal nueva = %+v", centro)
	}
	rows, _ := tx.Query(t.Context(), "SELECT kind FROM stock_locations WHERE branch_id = $1 ORDER BY kind", centro.ID)
	zones, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || !slices.Equal(zones, []string{"inspection", "sellable"}) {
		t.Errorf("zonas = %v, %v; se esperaba una de inspección y una de venta", zones, err)
	}

	// Cada cambio deja igual lo que no menciona.
	for _, tt := range []struct {
		change Change
		want   Branch
	}{
		{Change{Name: ptr(" Prueba  Sur ")}, Branch{centro.ID, centro.PublicID, "Prueba Sur", true}},
		{Change{IsActive: ptr(false)}, Branch{centro.ID, centro.PublicID, "Prueba Sur", false}},
		{Change{Name: ptr("Prueba Este")}, Branch{centro.ID, centro.PublicID, "Prueba Este", false}},
		{Change{IsActive: ptr(true)}, Branch{centro.ID, centro.PublicID, "Prueba Este", true}},
	} {
		got, err := s.Update(t.Context(), centro.ID, tt.change)
		if err != nil || got != tt.want {
			t.Errorf("Update = %+v, %v; se esperaba %+v", got, err, tt.want)
		}
		if saved, err := s.Find(t.Context(), centro.PublicID); err != nil || saved != tt.want {
			t.Errorf("quedó guardada %+v, %v; se esperaba %+v", saved, err, tt.want)
		}
	}
	if _, err := s.Find(t.Context(), uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("sucursal que no existe: %v", err)
	}
}

func TestNames(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		err        error
	}{
		{"Ñandú", "Ñandú", nil},
		{" Celular \t de\n Luis ", "Celular de Luis", nil},
		{strings.Repeat("ñ", 60), strings.Repeat("ñ", 60), nil},
		{strings.Repeat("ñ", 61), "", ErrInvalidName},
		{" \t ", "", ErrInvalidName},
		// PostgreSQL no guarda el carácter nulo: sin esto sería un fallo interno.
		{"Cen\x00tro", "", ErrInvalidName},
	} {
		if got, err := NormalizeName(tt.name); got != tt.want || !errors.Is(err, tt.err) {
			t.Errorf("NormalizeName(%q) = %q, %v; se esperaba %q, %v", tt.name, got, err, tt.want, tt.err)
		}
	}

	// Un conflicto aborta la transacción: cada caso, en la suya.
	for name, do := range map[string]func(*Service, int64) error{
		"crear con un nombre que no sirve": func(s *Service, _ int64) error { _, err := s.Create(t.Context(), " "); return err },
		"renombrar así": func(s *Service, id int64) error {
			_, err := s.Update(t.Context(), id, Change{Name: ptr(" ")})
			return err
		},
		"registrar un equipo así": func(s *Service, id int64) error {
			_, _, err := s.EnrollDevice(t.Context(), id, " ", Android)
			return err
		},
		"crear con un nombre repetido": func(s *Service, _ int64) error { _, err := s.Create(t.Context(), "PRUEBA centro"); return err },
		"renombrar con el de otra": func(s *Service, id int64) error {
			_, err := s.Update(t.Context(), id, Change{Name: ptr("PRUEBA centro")})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := New(nil).Bind(dbtest.Begin(t))
			if _, err := s.Create(t.Context(), "Prueba Centro"); err != nil {
				t.Fatal(err)
			}
			norte, err := s.Create(t.Context(), "Prueba Norte")
			if err != nil {
				t.Fatal(err)
			}
			want := ErrInvalidName
			if strings.Contains(name, "repetido") || strings.Contains(name, "otra") {
				want = ErrNameTaken
			}
			if err := do(s, norte.ID); !errors.Is(err, want) {
				t.Errorf("error = %v, se esperaba %v", err, want)
			}
		})
	}
}

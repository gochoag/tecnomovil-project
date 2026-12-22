package access

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/correlation"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

const (
	anaUser     = "acceso.ana"
	anaPassword = "la-clave-de-ana"
)

type fixture struct {
	*Service
	t      *testing.T
	tx     pgx.Tx
	ctx    context.Context
	ana    int64
	anaRef uuid.UUID
}

func setup(t *testing.T) fixture {
	t.Helper()
	tx := dbtest.Begin(t)
	f := fixture{Service: New(nil).Bind(poolTx{tx, t, new(bool)}), t: t, tx: tx, ctx: correlation.Start(t.Context())}
	hash, err := identity.HashPassword(t.Context(), anaPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(t.Context(), "INSERT INTO employees (full_name, username, password_hash) VALUES ('Ana', $1, $2) RETURNING id, public_id",
		anaUser, string(hash)).Scan(&f.ana, &f.anaRef); err != nil {
		t.Fatal(err)
	}
	return f
}

// poolTx hace de pool: con la transacción de un caso de uso abierta, lo que no va por ella iría por otra conexión.
type poolTx struct {
	pgx.Tx
	t    *testing.T
	busy *bool
}

func (p poolTx) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := p.Tx.Begin(ctx)
	*p.busy = true
	return openTx{tx, p.busy}, err
}

func (p poolTx) check(sql string) {
	if *p.busy {
		p.t.Errorf("fuera de la transacción del caso de uso: %s", sql)
	}
}

func (p poolTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	p.check(sql)
	if slices.Contains(args, any("succeeded")) {
		p.t.Errorf("anota que se hizo sin una transacción abierta: %s", sql)
	}
	return p.Tx.Exec(ctx, sql, args...)
}

func (p poolTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	p.check(sql)
	return p.Tx.Query(ctx, sql, args...)
}

func (p poolTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	p.check(sql)
	return p.Tx.QueryRow(ctx, sql, args...)
}

type openTx struct {
	pgx.Tx
	busy *bool
}

func (tx openTx) Commit(ctx context.Context) error {
	*tx.busy = false
	return tx.Tx.Commit(ctx)
}

func (tx openTx) Rollback(ctx context.Context) error {
	*tx.busy = false
	return tx.Tx.Rollback(ctx)
}

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	tag, err := f.tx.Exec(f.t.Context(), sql, args...)
	if err != nil || tag.RowsAffected() == 0 {
		f.t.Fatalf("%d filas: %s: %v", tag.RowsAffected(), sql, err)
	}
}

func (f fixture) signIn() (identity.OpenedSession, identity.Session) {
	f.t.Helper()
	opened, err := f.SignIn(f.ctx, anaUser, anaPassword)
	if err != nil {
		f.t.Fatal(err)
	}
	session, err := f.Session(f.ctx, opened.Token)
	if err != nil {
		f.t.Fatal(err)
	}
	return opened, session
}

// history devuelve lo que anotó la petición de la prueba, en orden: acción, resultado, motivo, persona y objeto.
func (f fixture) history() []string {
	f.t.Helper()
	rows, err := f.tx.Query(f.t.Context(), `
		SELECT concat_ws(' ', action, outcome, reason, 'por=' || coalesce(employee_id::text, 'nadie'), entity_type || '=' || entity_public_id)
		FROM audit_log WHERE correlation_id = $1 ORDER BY id`, correlation.ID(f.ctx))
	if err != nil {
		f.t.Fatal(err)
	}
	entries, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		f.t.Fatal(err)
	}
	return entries
}

func (f fixture) wantHistory(want ...string) {
	f.t.Helper()
	if got := f.history(); !slices.Equal(got, want) {
		f.t.Errorf("auditoría:\n%s\nse esperaba:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func (f fixture) by(entry string) string {
	return strings.NewReplacer("ANA_REF", f.anaRef.String(), "ANA", strconv.FormatInt(f.ana, 10)).Replace(entry)
}

func TestSignInHistory(t *testing.T) {
	f := setup(t)
	opened, _ := f.signIn()
	for _, tt := range []struct{ username, password string }{
		{anaUser, "otra-clave"},
		{"acceso.nadie", anaPassword},
	} {
		if _, err := f.SignIn(f.ctx, tt.username, tt.password); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("SignIn(%q, %q) = %v, se esperaba ErrInvalidCredentials", tt.username, tt.password, err)
		}
	}
	f.wantHistory(
		f.by("session.create succeeded por=ANA session="+opened.PublicID.String()),
		f.by("session.create denied wrong_password por=ANA employee=ANA_REF"),
	)
}

// Quien prueba claves desde fuera no llena el historial: el bloqueo lo limita a cinco filas.
func TestLockedAccountStopsWritingHistory(t *testing.T) {
	f := setup(t)
	for range 8 {
		if _, err := f.SignIn(f.ctx, anaUser, "otra-clave"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	if _, err := f.SignIn(f.ctx, anaUser, anaPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("con la cuenta bloqueada, la clave correcta dio %v", err)
	}
	if n := len(f.history()); n != 5 {
		t.Errorf("%d filas de auditoría, se esperaban 5", n)
	}
}

func TestSignOut(t *testing.T) {
	f := setup(t)
	opened, session := f.signIn()
	if err := f.SignOut(f.ctx, session); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Session(f.ctx, opened.Token); !errors.Is(err, identity.ErrNoSession) {
		t.Errorf("la sesión cerrada dio %v", err)
	}
	// Repetirlo no anota otro cierre.
	if err := f.SignOut(f.ctx, session); !errors.Is(err, identity.ErrNoSession) {
		t.Errorf("cerrar dos veces dio %v", err)
	}
	ref := "session=" + opened.PublicID.String()
	f.wantHistory(f.by("session.create succeeded por=ANA "+ref), f.by("session.revoke succeeded por=ANA "+ref))
}

func TestChangeCredentials(t *testing.T) {
	const newPassword = "otra-clave-larga"
	changes := map[string]struct {
		do           func(fixture, identity.Session, string) error
		action       string
		closesOthers bool
		verify       func(fixture)
	}{
		"clave": {func(f fixture, s identity.Session, current string) error {
			return f.ChangePassword(f.ctx, s, current, newPassword)
		}, "password.change", true, func(f fixture) {
			if _, err := f.SignIn(f.ctx, anaUser, anaPassword); !errors.Is(err, ErrInvalidCredentials) {
				f.t.Errorf("ingresar con la clave anterior dio %v", err)
			}
			if _, err := f.SignIn(f.ctx, anaUser, newPassword); err != nil {
				f.t.Errorf("ingresar con la clave nueva dio %v", err)
			}
		}},
		"PIN": {func(f fixture, s identity.Session, current string) error {
			return f.ChangePIN(f.ctx, s, current, "2580")
		}, "pin.change", false, func(f fixture) {
			var hashed bool
			if err := f.tx.QueryRow(f.ctx, "SELECT pin_hash LIKE '$argon2id$%' FROM employees WHERE id = $1", f.ana).Scan(&hashed); err != nil || !hashed {
				f.t.Errorf("la base no guarda la huella del PIN: %v, %v", hashed, err)
			}
		}},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			own, session := f.signIn()
			other, _ := f.signIn()
			if err := change.do(f, session, "no-es-la-clave"); !errors.Is(err, identity.ErrWrongPassword) {
				t.Errorf("con otra clave dio %v", err)
			}
			if err := change.do(f, session, anaPassword); err != nil {
				t.Fatal(err)
			}
			if _, err := f.Session(f.ctx, own.Token); err != nil {
				t.Errorf("la sesión desde la que se hizo el cambio dio %v", err)
			}
			if _, err := f.Session(f.ctx, other.Token); errors.Is(err, identity.ErrNoSession) != change.closesOthers {
				t.Errorf("la otra sesión dio %v; ¿debía cerrarse? %v", err, change.closesOthers)
			}
			f.wantHistory(
				f.by("session.create succeeded por=ANA session="+own.PublicID.String()),
				f.by("session.create succeeded por=ANA session="+other.PublicID.String()),
				f.by(change.action+" denied wrong_password por=ANA employee=ANA_REF"),
				f.by(change.action+" succeeded por=ANA employee=ANA_REF"),
			)
			change.verify(f)
			// Probar claves desde una sesión abierta también se bloquea.
			for range 5 {
				if err := change.do(f, session, "no-es-la-clave"); !errors.Is(err, identity.ErrWrongPassword) {
					t.Fatal(err)
				}
			}
			if err := change.do(f, session, anaPassword); !errors.Is(err, identity.ErrNoAttempts) {
				t.Errorf("tras cinco fallos dio %v", err)
			}
		})
	}
}

// Un dato que no sirve se rechaza sin gastar un intento.
func TestInvalidNewCredentials(t *testing.T) {
	f := setup(t)
	_, session := f.signIn()
	for range 6 {
		if err := f.ChangePassword(f.ctx, session, anaPassword, "corta"); !errors.Is(err, identity.ErrWeakPassword) {
			t.Fatalf("clave corta: %v", err)
		}
		if err := f.ChangePassword(f.ctx, session, anaPassword, anaPassword); !errors.Is(err, ErrSamePassword) {
			t.Fatalf("la misma clave: %v", err)
		}
		if err := f.ChangePIN(f.ctx, session, anaPassword, "1234"); !errors.Is(err, identity.ErrWeakPIN) {
			t.Fatalf("PIN obvio: %v", err)
		}
	}
	f.signIn()
}

func TestBranches(t *testing.T) {
	f := setup(t)
	f.exec("INSERT INTO branches (name, is_active) VALUES ('Acceso Centro', true), ('Acceso Norte', true), ('Acceso Sur', true), ('Acceso Cerrada', false)")
	f.exec(`INSERT INTO employee_branches (employee_id, branch_id, role_id)
		SELECT $1, b.id, r.id FROM branches b JOIN roles r ON r.code = CASE b.name WHEN 'Acceso Centro' THEN 'cashier' ELSE 'seller' END
		WHERE b.name IN ('Acceso Centro', 'Acceso Norte', 'Acceso Cerrada')`, f.ana)
	f.exec("INSERT INTO employees (full_name, username, password_hash) VALUES ('Luis', 'acceso.luis', 'x')")
	f.exec("INSERT INTO employee_branches (employee_id, branch_id, role_id) SELECT e.id, b.id, r.id FROM employees e, branches b, roles r WHERE e.username = 'acceso.luis' AND b.name = 'Acceso Sur' AND r.code = 'cashier'")
	f.exec("UPDATE roles SET name = 'Puesto ' || code WHERE code IN ('cashier', 'seller')")

	list := func(session identity.Session) []string {
		t.Helper()
		branches, err := f.Branches(f.ctx, session)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, b := range branches {
			// La base de desarrollo puede tener otras sucursales.
			if strings.HasPrefix(b.Name, "Acceso ") || !session.IsOwner {
				got = append(got, b.Name+": "+b.Role)
			}
		}
		return got
	}
	owner := identity.Session{EmployeeID: f.ana, IsOwner: true}
	for _, tt := range []struct {
		name    string
		session identity.Session
		want    []string
	}{
		{"solo las suyas, cada una con su puesto", identity.Session{EmployeeID: f.ana}, []string{"Acceso Centro: Puesto cashier", "Acceso Norte: Puesto seller"}},
		{"la dueña, todas las activas y sin puesto", owner, []string{"Acceso Centro: ", "Acceso Norte: ", "Acceso Sur: "}},
		{"quien no tiene sucursal, ninguna", identity.Session{EmployeeID: -1}, []string{}},
	} {
		if got := list(tt.session); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, se esperaba %q", tt.name, got, tt.want)
		}
	}
}

func TestServerCommands(t *testing.T) {
	f := setup(t)
	rosa := identity.Owner{FullName: "Rosa", Username: "acceso.rosa", Email: "acceso.rosa@tienda.example"}
	if err := f.CreateOwner(f.ctx, rosa, "corta"); !errors.Is(err, identity.ErrWeakPassword) {
		t.Errorf("clave corta: %v", err)
	}
	if err := f.CreateOwner(f.ctx, rosa, "la-clave-de-rosa"); err != nil {
		t.Fatal(err)
	}
	if err := f.CreateOwner(f.ctx, rosa, "la-clave-de-rosa"); !errors.Is(err, identity.ErrUsernameTaken) {
		t.Errorf("usuario repetido: %v", err)
	}
	password, err := f.ResetPassword(f.ctx, anaUser)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ResetPassword(f.ctx, "acceso.nadie"); !errors.Is(err, identity.ErrEmployeeNotFound) {
		t.Errorf("persona que no existe: %v", err)
	}
	var rosaRef uuid.UUID
	if err := f.tx.QueryRow(t.Context(), "SELECT public_id FROM employees WHERE username = $1 AND email = $2 AND is_owner", rosa.Username, rosa.Email).Scan(&rosaRef); err != nil {
		t.Fatal(err)
	}
	f.wantHistory(
		"employee.create succeeded server_command por=nadie employee="+rosaRef.String(),
		f.by("password.reset succeeded server_command por=nadie employee=ANA_REF"),
	)
	if _, err := f.SignIn(f.ctx, anaUser, password); err != nil {
		t.Errorf("ingresar con la clave temporal: %v", err)
	}
}

// Las demás pruebas enlazan el servicio a su transacción. Esta lo usa como producción, sobre el pool.
func TestNew(t *testing.T) {
	if _, err := New(dbtest.Pool(t)).ResetPassword(t.Context(), "acceso.nadie"); !errors.Is(err, identity.ErrEmployeeNotFound) {
		t.Errorf("error = %v, se esperaba ErrEmployeeNotFound", err)
	}
}

// failingTx falla al anotar la auditoría, el último paso de cada caso de uso.
type failingTx struct{ pgx.Tx }

var errAudit = errors.New("fallo de prueba")

func (tx failingTx) Begin(ctx context.Context) (pgx.Tx, error) {
	inner, err := tx.Tx.Begin(ctx)
	return failingTx{inner}, err
}

func (tx failingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.Contains(sql, "INSERT INTO audit_log") {
		return pgconn.CommandTag{}, errAudit
	}
	return tx.Tx.Exec(ctx, sql, args...)
}

// Sin auditoría no hay cambio: todo se revierte.
func TestLateFailureRollsBack(t *testing.T) {
	const state = `
		SELECT concat_ws(' | ',
			(SELECT string_agg(concat_ws(',', username, password_hash, pin_hash, temporary_password_expires_at), ' ' ORDER BY id) FROM employees WHERE username LIKE 'acceso.%'),
			(SELECT string_agg(concat_ws(',', s.id, s.revoked_at), ' ' ORDER BY s.id) FROM sessions s JOIN employees e ON e.id = s.employee_id WHERE e.username LIKE 'acceso.%'))`
	f := setup(t)
	_, session := f.signIn()
	broken := New(nil).Bind(failingTx{f.tx})
	read := func() (s string) {
		t.Helper()
		if err := f.tx.QueryRow(t.Context(), state).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := read()
	for name, do := range map[string]func() error{
		"ingresar": func() error {
			opened, err := broken.SignIn(f.ctx, anaUser, anaPassword)
			if _, sessionErr := f.Session(f.ctx, opened.Token); !errors.Is(sessionErr, identity.ErrNoSession) {
				t.Errorf("quedó una sesión abierta: %v", sessionErr)
			}
			return err
		},
		// Un rechazo que no se pudo anotar no se responde como una clave incorrecta más.
		"clave incorrecta": func() error { _, err := broken.SignIn(f.ctx, anaUser, "otra-clave"); return err },
		"cerrar sesión":    func() error { return broken.SignOut(f.ctx, session) },
		"cambiar clave":    func() error { return broken.ChangePassword(f.ctx, session, anaPassword, "otra-clave-larga") },
		"cambiar PIN":      func() error { return broken.ChangePIN(f.ctx, session, anaPassword, "2580") },
		"crear dueña": func() error {
			return broken.CreateOwner(f.ctx, identity.Owner{FullName: "Rosa", Username: "acceso.rosa"}, "la-clave-de-rosa")
		},
		"clave temporal": func() error { _, err := broken.ResetPassword(f.ctx, anaUser); return err },
	} {
		if err := do(); !errors.Is(err, errAudit) {
			t.Errorf("%s: %v, se esperaba el fallo de la auditoría", name, err)
		}
		if after := read(); after != before {
			t.Errorf("%s dejó cambios:\n%s\nantes:\n%s", name, after, before)
		}
		f.exec("UPDATE employees SET failed_attempts = 0, locked_until = NULL WHERE id = $1", f.ana)
	}
}

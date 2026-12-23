package access

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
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
	dbtest.InitialRoles(t, tx)
	f := fixture{Service: New(nil).Bind(poolTx{tx, t, new(bool)}), t: t, tx: tx, ctx: correlation.Start(t.Context())}
	if err := tx.QueryRow(t.Context(), "INSERT INTO employees (full_name, username, password_hash) VALUES ('Ana', $1, $2) RETURNING id, public_id",
		anaUser, dbtest.SecretHash(anaPassword)).Scan(&f.ana, &f.anaRef); err != nil {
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

var (
	writeRe = regexp.MustCompile(`\b(INSERT|UPDATE|DELETE)\b`)
	// Contar un intento, darlo por bueno y anotar un rechazo no son parte de un cambio.
	looseWriteRe = regexp.MustCompile(`^-- name: (ReservePasswordAttempt|ReservePINAttempt|AcceptPassword|AcceptPIN|InsertEntry) `)
)

func (p poolTx) check(sql string) {
	if *p.busy {
		p.t.Errorf("fuera de la transacción del caso de uso: %s", sql)
	}
	if writeRe.MatchString(sql) && !looseWriteRe.MatchString(sql) {
		p.t.Errorf("escribe sin una transacción abierta: %s", sql)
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

// history devuelve lo que anotó la petición de la prueba, en orden: acción, resultado, motivo, persona, objeto,
// equipo, sucursal y datos nuevos.
func (f fixture) history() []string {
	f.t.Helper()
	rows, err := f.tx.Query(f.t.Context(), `
		SELECT concat_ws(' ', a.action, a.outcome, a.reason, 'por=' || coalesce(a.employee_id::text, 'nadie'),
			a.entity_type || '=' || a.entity_public_id, 'equipo=' || d.code, 'en=' || b.name, a.changes)
		FROM audit_log a LEFT JOIN devices d ON d.id = a.device_id LEFT JOIN branches b ON b.id = a.branch_id
		WHERE a.correlation_id = $1 ORDER BY a.id`, correlation.ID(f.ctx))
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

	list := func(person identity.Person) []string {
		t.Helper()
		branches, err := f.Branches(f.ctx, person)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, b := range branches {
			// La base de desarrollo puede tener otras sucursales.
			if strings.HasPrefix(b.Name, "Acceso ") || !person.IsOwner {
				got = append(got, fmt.Sprintf("%s: %s %v", b.Name, b.Role, b.Permissions))
			}
		}
		return got
	}
	owner := identity.Person{EmployeeID: f.ana, IsOwner: true}
	for _, tt := range []struct {
		name   string
		person identity.Person
		want   []string
	}{
		{"solo las suyas, cada una con su puesto y sus permisos", identity.Person{EmployeeID: f.ana}, []string{"Acceso Centro: Puesto cashier [device.revoke]", "Acceso Norte: Puesto seller []"}},
		{"la dueña, todas las activas y sin puesto", owner, []string{"Acceso Centro:  [device.revoke]", "Acceso Norte:  [device.revoke]", "Acceso Sur:  [device.revoke]"}},
		{"quien no tiene sucursal, ninguna", identity.Person{EmployeeID: -1}, []string{}},
	} {
		if got := list(tt.person); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, se esperaba %q", tt.name, got, tt.want)
		}
	}
}

func TestServerCommands(t *testing.T) {
	f := setup(t)
	rosa := identity.Profile{FullName: "Rosa", Username: "acceso.rosa", Email: "acceso.rosa@tienda.example"}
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
			(SELECT string_agg(concat_ws(',', full_name, username, email, is_active, password_hash, pin_hash, temporary_password_expires_at), ' ' ORDER BY id) FROM employees),
			(SELECT string_agg(eb::text, ' ' ORDER BY employee_id, branch_id) FROM employee_branches eb),
			(SELECT string_agg(r::text, ' ' ORDER BY id) FROM roles r),
			(SELECT string_agg(rp::text, ' ' ORDER BY role_id, permission_code) FROM role_permissions rp),
			(SELECT string_agg(concat_ws(',', s.id, s.token_hash, s.revoked_at), ' ' ORDER BY s.id) FROM sessions s JOIN employees e ON e.id = s.employee_id WHERE e.username LIKE 'acceso.%'),
			(SELECT string_agg(concat_ws(',', name, is_active), ' ' ORDER BY id) FROM branches WHERE name LIKE 'Acceso %'),
			(SELECT string_agg(concat_ws(',', d.code, d.status, d.branch_id, d.last_seen_at), ' ' ORDER BY d.id) FROM devices d JOIN branches b ON b.id = d.branch_id WHERE b.name LIKE 'Acceso %'),
			(SELECT count(*) FROM stock_locations))`
	s := newShop(t)
	f, rosa := s.fixture, s.web("rosa")
	s.device("ZZA1", "Centro", "android", "active")
	active := s.device("ZZA2", "Centro", "windows", "active")
	pending := s.device("ZZA3", "Centro", "android", "pending")
	_, session := f.signIn()
	opened, own := s.signInPOS("ZZA1", "luis")
	if err := s.ChangePIN(f.ctx, own, anaPassword, pin); err != nil {
		t.Fatal(err)
	}
	name, off := "Acceso Nueva", false
	luis, sofia, cashier := s.web("luis").EmployeePublicID, s.web("sofia").EmployeePublicID, s.role("cashier")
	s.exec("UPDATE employees SET is_active = false WHERE username = 'acceso.sofia'")
	unused := s.newRole("Acceso Técnico")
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
		"cambiar PIN":      func() error { return broken.ChangePIN(f.ctx, session, anaPassword, "1470") },
		"crear dueña": func() error {
			return broken.CreateOwner(f.ctx, identity.Profile{FullName: "Elsa", Username: "acceso.elsa"}, "la-clave-de-elsa")
		},
		"clave temporal": func() error { _, err := broken.ResetPassword(f.ctx, anaUser); return err },
		"crear sucursal": func() error { _, err := broken.CreateBranch(f.ctx, rosa, name); return err },
		"cambiar sucursal": func() error {
			_, err := broken.UpdateBranch(f.ctx, rosa, s.branch("Centro"), branches.Change{Name: &name})
			return err
		},
		"registrar persona": func() error {
			_, _, err := broken.CreateEmployee(f.ctx, rosa, identity.Profile{FullName: "Eva", Username: "acceso.eva"})
			return err
		},
		"corregir persona": func() error {
			return broken.UpdateEmployee(f.ctx, rosa, luis, identity.ProfileChange{FullName: &name})
		},
		"dar de baja":           func() error { return broken.DeactivateEmployee(f.ctx, rosa, luis) },
		"reactivar":             func() error { _, err := broken.ReactivateEmployee(f.ctx, rosa, sofia); return err },
		"clave temporal en web": func() error { _, err := broken.ResetEmployeePassword(f.ctx, rosa, luis); return err },
		"dar puesto":            func() error { return broken.AssignEmployee(f.ctx, rosa, luis, s.branch("Centro"), cashier) },
		"quitar puesto":         func() error { return broken.UnassignEmployee(f.ctx, rosa, luis, s.branch("Norte")) },
		"cerrar una sesión":     func() error { return broken.CloseEmployeeSession(f.ctx, rosa, luis, own.PublicID) },
		"cerrar las sesiones":   func() error { return broken.CloseEmployeeSessions(f.ctx, rosa, luis) },
		"crear puesto":          func() error { _, err := broken.CreateRole(f.ctx, rosa, name, []string{revokeDevice}); return err },
		"desactivar puesto": func() error {
			_, err := broken.UpdateRole(f.ctx, rosa, unused, identity.RoleChange{IsActive: &off})
			return err
		},
		"cambiar permisos": func() error {
			_, err := broken.UpdateRole(f.ctx, rosa, cashier, identity.RoleChange{Permissions: []string{}})
			return err
		},
		"rechazo con una persona": func() error { return broken.DeactivateEmployee(f.ctx, session, luis) },
		"rechazo por permiso":     func() error { _, err := broken.CreateBranch(f.ctx, session, name); return err },
		"rechazo al listar":       func() error { _, err := broken.AllBranches(f.ctx, session); return err },
		"registrar equipo": func() error {
			_, err := broken.EnrollDevice(f.ctx, "acceso.luis", anaPassword, "Celular", branches.Android)
			return err
		},
		"autorizar equipo": func() error { return broken.AuthorizeDevice(f.ctx, rosa, pending, s.branch("Norte")) },
		"mover equipo":     func() error { return broken.MoveDevice(f.ctx, rosa, active, s.branch("Norte")) },
		"mover el propio":  func() error { return broken.MoveOwnDevice(f.ctx, own, s.branch("Norte")) },
		"bloquear equipo":  func() error { return broken.RevokeDevice(f.ctx, rosa, active) },
		"ingresar en el POS": func() error {
			_, err := broken.SignInPOS(f.ctx, "ZZA1", "acceso.luis", anaPassword)
			return err
		},
		"cambiar de persona": func() error { _, err := broken.SwitchPerson(f.ctx, "ZZA1", "acceso.luis", pin); return err },
		"PIN incorrecto":     func() error { _, err := broken.SwitchPerson(f.ctx, "ZZA1", "acceso.luis", "1470"); return err },
	} {
		if err := do(); !errors.Is(err, errAudit) {
			t.Errorf("%s: %v, se esperaba el fallo de la auditoría", name, err)
		}
		if after := read(); after != before {
			t.Errorf("%s dejó cambios:\n%s\nantes:\n%s", name, after, before)
		}
		f.exec("UPDATE employees SET failed_attempts = 0, locked_until = NULL, pin_failed_attempts = 0, pin_locked_until = NULL WHERE username LIKE 'acceso.%'")
	}
	// Quien estaba en la caja sigue ahí: un cambio de persona fallido no le quita su token.
	if !s.isOpen(opened) {
		t.Error("la sesión anterior dejó de servir")
	}
}

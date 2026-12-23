package access

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/token"
)

// raceDB confirma de verdad, sin escribir el historial: el rol de la API no podría borrarlo al terminar la prueba.
// beforeCommit corre en lugar de la auditoría, el último paso de cada caso de uso, con sus filas todavía retenidas.
type raceDB struct {
	pool         *pgxpool.Pool
	beforeCommit func(pid uint32)
}

func (db raceDB) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := db.pool.Begin(ctx)
	return raceTx{tx, db.beforeCommit}, err
}

type raceTx struct {
	pgx.Tx
	beforeCommit func(pid uint32)
}

func (tx raceTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if !strings.Contains(sql, "INSERT INTO audit_log") {
		return tx.Tx.Exec(ctx, sql, args...)
	}
	if tx.Tx == nil {
		return pgconn.CommandTag{}, nil
	}
	if tx.beforeCommit != nil {
		tx.beforeCommit(tx.Conn().PgConn().PID())
	}
	// Sus claves foráneas retienen estas filas: sin esto, un interbloqueo con la auditoría no se vería.
	for i, table := range []string{"employees", "devices", "branches"} {
		if _, err := tx.Tx.Exec(ctx, "SELECT FROM "+table+" WHERE id = $1 FOR KEY SHARE", args[i]); err != nil {
			return pgconn.CommandTag{}, err
		}
	}
	return pgconn.CommandTag{}, nil
}

func raceService(pool *pgxpool.Pool, beforeCommit func(pid uint32)) *Service {
	return &Service{
		db: raceDB{pool, beforeCommit}, identity: identity.New(pool), branches: branches.New(pool),
		// Los rechazos se anotan fuera de la transacción.
		audit: audit.New(nil).Bind(raceTx{}),
	}
}

// waitBlocked espera a que otra conexión se quede esperando a la de pid.
func waitBlocked(t *testing.T, pool *pgxpool.Pool, pid uint32) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var waiting bool
		if err := pool.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE $1::integer = ANY (pg_blocking_pids(pid)))", int32(pid)).Scan(&waiting); err != nil {
			t.Error(err)
			return
		}
		if waiting {
			return
		}
		if time.Now().After(deadline) {
			t.Error("la segunda operación no esperó a la primera")
			return
		}
	}
}

// race ejecuta first y, justo antes de que confirme, lanza second y comprueba que se queda esperándolo.
func race(t *testing.T, pool *pgxpool.Pool, first, second func(*Service) error) (error, error) {
	t.Helper()
	done := make(chan error, 1)
	launched := false
	firstErr := first(raceService(pool, func(pid uint32) {
		launched = true
		go func() { done <- second(raceService(pool, nil)) }()
		waitBlocked(t, pool, pid)
	}))
	if !launched {
		t.Fatalf("la primera operación no llegó a confirmar: %v", firstErr)
	}
	return firstErr, result(t, done)
}

// result espera a la segunda operación. Con límite: si se agota el de go test, no se borra lo creado.
func result(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("la segunda operación no terminó")
		return nil
	}
}

func TestRaces(t *testing.T) {
	pool := dbtest.Pool(t)
	// Lo creado lleva este nombre, para borrarlo al terminar.
	id := uuid.NewString()[:8]
	centro, norte, code := "Carrera "+id+" Centro", "Carrera "+id+" Norte", "Z"+strings.ToUpper(id[:5])
	ana, luis, rosa, pedro := "carrera."+id+".ana", "carrera."+id+".luis", "carrera."+id+".rosa", "carrera."+id+".pedro"
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	clean := func() {
		exec("DELETE FROM sessions WHERE employee_id IN (SELECT id FROM employees WHERE username LIKE $1)", "carrera."+id+".%")
		exec("DELETE FROM devices WHERE branch_id IN (SELECT id FROM branches WHERE name LIKE $1)", "Carrera "+id+"%")
		exec("DELETE FROM employee_branches WHERE employee_id IN (SELECT id FROM employees WHERE username LIKE $1)", "carrera."+id+".%")
		exec("DELETE FROM employees WHERE username LIKE $1", "carrera."+id+".%")
		exec("DELETE FROM stock_locations WHERE branch_id IN (SELECT id FROM branches WHERE name LIKE $1)", "Carrera "+id+"%")
		exec("DELETE FROM branches WHERE name LIKE $1", "Carrera "+id+"%")
		exec("DELETE FROM role_permissions WHERE role_id IN (SELECT id FROM roles WHERE name LIKE $1)", "Carrera "+id+"%")
		exec("DELETE FROM roles WHERE name LIKE $1", "Carrera "+id+"%")
	}
	t.Cleanup(clean)
	publicID := func(from string, args ...any) (id uuid.UUID) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT public_id FROM "+from, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	session := func(username string) (s identity.Session) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT id, public_id, is_owner FROM employees WHERE username = $1", username).
			Scan(&s.EmployeeID, &s.EmployeePublicID, &s.IsOwner); err != nil {
			t.Fatal(err)
		}
		return s
	}
	var device uuid.UUID
	reset := func(status string) {
		t.Helper()
		clean()
		exec("INSERT INTO branches (name) VALUES ($1), ($2)", centro, norte)
		exec("INSERT INTO employees (full_name, username, password_hash, pin_hash, is_owner) VALUES ('Ana', $1, $4, $5, false), ('Luis', $2, $4, $5, false), ('Rosa', $3, $4, $5, true), ('Pedro', $6, $4, $5, true)",
			ana, luis, rosa, dbtest.SecretHash(anaPassword), dbtest.SecretHash(pin), pedro)
		exec("INSERT INTO employee_branches (employee_id, branch_id, role_id) SELECT e.id, b.id, r.id FROM employees e, branches b, roles r WHERE e.username IN ($1, $2) AND b.name = $3 AND r.code = 'cashier'", ana, luis, centro)
		exec("INSERT INTO devices (branch_id, code, name, platform, status, credential_hash) SELECT id, $2, 'PC', 'windows', $3, $4 FROM branches WHERE name = $1",
			centro, code, status, token.Hash(id))
		device = publicID("devices WHERE code = $1", code)
	}
	openSessions := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM sessions s JOIN devices d ON d.id = s.device_id WHERE d.code = $1 AND s.revoked_at IS NULL", code).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	deviceState := func() (state string) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT d.status || ' ' || b.name FROM devices d JOIN branches b ON b.id = d.branch_id WHERE d.code = $1", code).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	signIn := func(opened *identity.OpenedSession) func(*Service) error {
		return func(s *Service) (err error) {
			*opened, err = s.SignInPOS(t.Context(), id, ana, anaPassword)
			return err
		}
	}
	revoke := func(s *Service) error { return s.RevokeDevice(t.Context(), session(rosa), device) }
	var one, two identity.OpenedSession
	// openSession es la de Ana en el equipo.
	openSession := func() identity.Session {
		t.Helper()
		s := raceService(pool, nil)
		if err := signIn(&one)(s); err != nil {
			t.Fatal(err)
		}
		own, err := s.POSSession(t.Context(), one.Token)
		if err != nil {
			t.Fatal(err)
		}
		return own
	}

	t.Run("bloquear mientras alguien ingresa cierra también esa sesión", func(t *testing.T) {
		reset(branches.DeviceActive)
		signInErr, revokeErr := race(t, pool, signIn(&one), revoke)
		if signInErr != nil || revokeErr != nil || openSessions() != 0 {
			t.Errorf("ingresar: %v, bloquear: %v, %d sesiones abiertas", signInErr, revokeErr, openSessions())
		}
	})
	t.Run("ingresar mientras lo bloquean se rechaza", func(t *testing.T) {
		reset(branches.DeviceActive)
		revokeErr, signInErr := race(t, pool, revoke, signIn(&one))
		if revokeErr != nil || !errors.Is(signInErr, branches.ErrDeviceRevoked) || openSessions() != 0 {
			t.Errorf("bloquear: %v, ingresar: %v, %d sesiones abiertas", revokeErr, signInErr, openSessions())
		}
	})
	t.Run("cambiar de persona mientras lo bloquean se rechaza", func(t *testing.T) {
		reset(branches.DeviceActive)
		if err := signIn(&one)(raceService(pool, nil)); err != nil {
			t.Fatal(err)
		}
		revokeErr, switchErr := race(t, pool, revoke, func(s *Service) error {
			_, err := s.SwitchPerson(t.Context(), id, ana, pin)
			return err
		})
		if revokeErr != nil || !errors.Is(switchErr, branches.ErrDeviceRevoked) || openSessions() != 0 {
			t.Errorf("bloquear: %v, cambiar: %v, %d sesiones abiertas", revokeErr, switchErr, openSessions())
		}
	})
	t.Run("bloquearlo mientras alguien cierra su sesión hace las dos cosas", func(t *testing.T) {
		reset(branches.DeviceActive)
		own := openSession()
		signOutErr, revokeErr := race(t, pool, func(s *Service) error { return s.SignOut(t.Context(), own) }, revoke)
		if state := deviceState(); signOutErr != nil || revokeErr != nil || state != "revoked "+centro || openSessions() != 0 {
			t.Errorf("cerrar sesión: %v, bloquear: %v, quedó %s con %d sesiones abiertas", signOutErr, revokeErr, state, openSessions())
		}
	})
	t.Run("cerrar sesión mientras lo bloquean la encuentra cerrada", func(t *testing.T) {
		reset(branches.DeviceActive)
		own := openSession()
		revokeErr, signOutErr := race(t, pool, revoke, func(s *Service) error { return s.SignOut(t.Context(), own) })
		if state := deviceState(); revokeErr != nil || !errors.Is(signOutErr, identity.ErrNoSession) || state != "revoked "+centro {
			t.Errorf("bloquear: %v, cerrar sesión: %v, quedó %s", revokeErr, signOutErr, state)
		}
	})
	t.Run("ingresar dos veces a la vez deja una sesión", func(t *testing.T) {
		reset(branches.DeviceActive)
		firstErr, secondErr := race(t, pool, signIn(&one), signIn(&two))
		_, sessionErr := raceService(pool, nil).POSSession(t.Context(), two.Token)
		if firstErr != nil || secondErr != nil || sessionErr != nil || openSessions() != 1 {
			t.Errorf("ingresos: %v y %v, sesión de la segunda: %v, %d abiertas", firstErr, secondErr, sessionErr, openSessions())
		}
	})
	t.Run("llevarse un celular mientras lo bloquean no lo revive", func(t *testing.T) {
		reset(branches.DeviceActive)
		exec("UPDATE devices SET platform = 'android' WHERE code = $1", code)
		exec("INSERT INTO employee_branches (employee_id, branch_id, role_id) SELECT e.id, b.id, r.id FROM employees e, branches b, roles r WHERE e.username = $1 AND b.name = $2 AND r.code = 'seller'", ana, norte)
		own := openSession()
		target := publicID("branches WHERE name = $1", norte)
		revokeErr, moveErr := race(t, pool, revoke, func(s *Service) error { return s.MoveOwnDevice(t.Context(), own, target) })
		if state := deviceState(); revokeErr != nil || !errors.Is(moveErr, branches.ErrDeviceStatus) || state != "revoked "+centro {
			t.Errorf("bloquear: %v, llevárselo: %v, quedó %s", revokeErr, moveErr, state)
		}
	})
	t.Run("dos autorizaciones a la vez: vale la primera", func(t *testing.T) {
		reset(branches.DevicePending)
		authorize := func(branch string) func(*Service) error {
			return func(s *Service) error {
				return s.AuthorizeDevice(t.Context(), session(rosa), device, publicID("branches WHERE name = $1", branch))
			}
		}
		firstErr, secondErr := race(t, pool, authorize(norte), authorize(centro))
		if state := deviceState(); firstErr != nil || !errors.Is(secondErr, branches.ErrDeviceStatus) || state != "active "+norte {
			t.Errorf("autorizar: %v y %v, quedó %s", firstErr, secondErr, state)
		}
	})
	t.Run("bloquear uno que se están llevando a otro local ya no le toca", func(t *testing.T) {
		reset(branches.DeviceActive)
		moveErr, revokeErr := race(t, pool, func(s *Service) error {
			return s.MoveDevice(t.Context(), session(rosa), device, publicID("branches WHERE name = $1", norte))
		}, func(s *Service) error { return s.RevokeDevice(t.Context(), session(ana), device) })
		if state := deviceState(); moveErr != nil || !errors.Is(revokeErr, ErrOutOfReach) || state != "active "+norte {
			t.Errorf("mover: %v, bloquear: %v, quedó %s", moveErr, revokeErr, state)
		}
	})
	t.Run("dos equipos nuevos a la vez reciben códigos distintos", func(t *testing.T) {
		reset(branches.DeviceActive)
		// Dos personas: con la misma, la segunda esperaría por su fila y no por el código.
		enroll := func(username string) func(*Service) error {
			return func(s *Service) error {
				_, err := s.EnrollDevice(t.Context(), username, anaPassword, "Celular", branches.Android)
				return err
			}
		}
		firstErr, secondErr := race(t, pool, enroll(ana), enroll(luis))
		rows, _ := pool.Query(t.Context(), "SELECT DISTINCT d.code FROM devices d JOIN branches b ON b.id = d.branch_id WHERE b.name = $1 AND d.code <> $2", centro, code)
		codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if firstErr != nil || secondErr != nil || err != nil || len(codes) != 2 {
			t.Errorf("registrar: %v y %v, códigos %v, %v", firstErr, secondErr, codes, err)
		}
	})
	t.Run("dos sucursales con el mismo nombre a la vez: vale la primera", func(t *testing.T) {
		reset(branches.DeviceActive)
		create := func(name string) func(*Service) error {
			return func(s *Service) error {
				_, err := s.CreateBranch(t.Context(), session(rosa), name)
				return err
			}
		}
		firstErr, secondErr := race(t, pool, create("Carrera "+id+" Sur"), create("CARRERA "+id+" sur"))
		if firstErr != nil || !errors.Is(secondErr, branches.ErrNameTaken) {
			t.Errorf("crear: %v y %v", firstErr, secondErr)
		}
	})

	// Personas y puestos.
	ref := func(username string) uuid.UUID { return publicID("employees WHERE username = $1", username) }
	// open cuenta las sesiones abiertas de una persona.
	open := func(username string) (n int) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM sessions s JOIN employees e ON e.id = s.employee_id WHERE e.username = $1 AND s.revoked_at IS NULL", username).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	isActive := func(username string) (active bool) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT is_active FROM employees WHERE username = $1", username).Scan(&active); err != nil {
			t.Fatal(err)
		}
		return active
	}
	deactivate := func(by, who string) func(*Service) error {
		return func(s *Service) error { return s.DeactivateEmployee(t.Context(), session(by), ref(who)) }
	}
	resetAna := func(s *Service) error {
		_, err := s.ResetEmployeePassword(t.Context(), session(rosa), ref(ana))
		return err
	}
	webSignIn := func(s *Service) error { _, err := s.SignIn(t.Context(), ana, anaPassword); return err }

	type row struct {
		table string
		id    uuid.UUID
	}
	// waitsFor comprueba que do espera por held antes de tomar next, la que sigue en el orden acordado, y devuelve cómo termina.
	waitsFor := func(t *testing.T, held, next row, do func(*Service) error) error {
		t.Helper()
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		// FOR SHARE: solo espera quien retiene la fila para cambiarla. Dos que la compartieran se trabarían al guardar.
		if _, err := tx.Exec(t.Context(), "SELECT FROM "+held.table+" WHERE public_id = $1 FOR SHARE", held.id); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- do(raceService(pool, nil)) }()
		waitBlocked(t, pool, tx.Conn().PgConn().PID())
		if _, err := pool.Exec(t.Context(), "SELECT FROM "+next.table+" WHERE public_id = $1 FOR UPDATE NOWAIT", next.id); err != nil {
			t.Errorf("espera por %s con %s ya retenida: %v", held.table, next.table, err)
		}
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
		return result(t, done)
	}

	for _, tt := range []struct{ first, second string }{{rosa, pedro}, {pedro, rosa}} {
		t.Run("dos dueños se dan de baja a la vez: queda uno", func(t *testing.T) {
			reset(branches.DeviceActive)
			firstErr, secondErr := race(t, pool, deactivate(tt.first, tt.second), deactivate(tt.second, tt.first))
			if firstErr != nil || !errors.Is(secondErr, identity.ErrNoSession) || !isActive(tt.first) || isActive(tt.second) {
				t.Errorf("bajas: %v y %v; activos: %v y %v", firstErr, secondErr, isActive(tt.first), isActive(tt.second))
			}
		})
	}
	for _, tt := range []struct{ by, who string }{{pedro, rosa}, {rosa, pedro}} {
		t.Run("retiene a las dos personas en orden, las pida quien las pida", func(t *testing.T) {
			reset(branches.DeviceActive)
			// Rosa se registró antes. Con este cambio su fila queda escrita después de la de Pedro: el orden no sale de la tabla.
			exec("UPDATE employees SET email = $1 || '@tienda.example' WHERE username = $1", rosa)
			if err := waitsFor(t, row{"employees", ref(rosa)}, row{"employees", ref(pedro)}, func(s *Service) error {
				return s.UpdateEmployee(t.Context(), session(tt.by), ref(tt.who), identity.ProfileChange{})
			}); err != nil {
				t.Error(err)
			}
		})
	}
	for name, end := range map[string]func(*Service) error{
		"darla de baja":    deactivate(rosa, ana),
		"dar una temporal": resetAna,
		"cerrarlas todas":  func(s *Service) error { return s.CloseEmployeeSessions(t.Context(), session(rosa), ref(ana)) },
	} {
		t.Run(name+" mientras ingresa cierra también esa sesión", func(t *testing.T) {
			for from, ingress := range map[string]func(*Service) error{"web": webSignIn, "POS": signIn(&one)} {
				reset(branches.DeviceActive)
				signInErr, endErr := race(t, pool, ingress, end)
				if signInErr != nil || endErr != nil || open(ana) != 0 {
					t.Errorf("%s: ingresar: %v, %s: %v, %d sesiones abiertas", from, signInErr, name, endErr, open(ana))
				}
			}
		})
	}
	for name, end := range map[string]func(*Service) error{"la dan de baja": deactivate(rosa, ana), "le cambian la clave": resetAna} {
		t.Run("ingresar mientras "+name+" se rechaza", func(t *testing.T) {
			for from, ingress := range map[string]func(*Service) error{"web": webSignIn, "POS": signIn(&one)} {
				reset(branches.DeviceActive)
				endErr, signInErr := race(t, pool, end, ingress)
				if endErr != nil || !errors.Is(signInErr, ErrInvalidCredentials) || open(ana) != 0 {
					t.Errorf("%s: %s: %v, ingresar: %v, %d sesiones abiertas", from, name, endErr, signInErr, open(ana))
				}
			}
		})
	}
	t.Run("volver con el PIN mientras la dan de baja se rechaza", func(t *testing.T) {
		reset(branches.DeviceActive)
		openSession()
		endErr, switchErr := race(t, pool, deactivate(rosa, ana), func(s *Service) error {
			_, err := s.SwitchPerson(t.Context(), id, ana, pin)
			return err
		})
		if endErr != nil || !errors.Is(switchErr, ErrInvalidCredentials) || open(ana) != 0 {
			t.Errorf("baja: %v, volver: %v, %d sesiones abiertas", endErr, switchErr, open(ana))
		}
	})
	t.Run("darla de baja mientras cierra su sesión hace las dos cosas", func(t *testing.T) {
		reset(branches.DeviceActive)
		own := openSession()
		signOutErr, endErr := race(t, pool, func(s *Service) error { return s.SignOut(t.Context(), own) }, deactivate(rosa, ana))
		if signOutErr != nil || endErr != nil || isActive(ana) || open(ana) != 0 {
			t.Errorf("cerrar sesión: %v, baja: %v, activa: %v, %d sesiones abiertas", signOutErr, endErr, isActive(ana), open(ana))
		}
	})
	t.Run("dos reactivaciones a la vez: sirve la clave de la primera", func(t *testing.T) {
		reset(branches.DeviceActive)
		exec("UPDATE employees SET is_active = false WHERE username = $1", ana)
		var password, other string
		reactivate := func(by string, password *string) func(*Service) error {
			return func(s *Service) (err error) {
				*password, err = s.ReactivateEmployee(t.Context(), session(by), ref(ana))
				return err
			}
		}
		firstErr, secondErr := race(t, pool, reactivate(rosa, &password), reactivate(pedro, &other))
		_, signInErr := raceService(pool, nil).SignIn(t.Context(), ana, password)
		if firstErr != nil || !errors.Is(secondErr, identity.ErrEmployeeStatus) || signInErr != nil {
			t.Errorf("reactivar: %v y %v, ingresar con la primera: %v", firstErr, secondErr, signInErr)
		}
	})
	t.Run("dos personas con el mismo usuario a la vez: vale la primera", func(t *testing.T) {
		reset(branches.DeviceActive)
		create := func(by string) func(*Service) error {
			return func(s *Service) error {
				_, _, err := s.CreateEmployee(t.Context(), session(by), identity.Profile{FullName: "Eva", Username: "carrera." + id + ".eva"})
				return err
			}
		}
		firstErr, secondErr := race(t, pool, create(rosa), create(pedro))
		if firstErr != nil || !errors.Is(secondErr, identity.ErrUsernameTaken) {
			t.Errorf("registrar: %v y %v", firstErr, secondErr)
		}
	})

	var role uuid.UUID
	// resetRole deja además un puesto que nadie tiene, sin permisos.
	resetRole := func() {
		t.Helper()
		reset(branches.DeviceActive)
		exec("INSERT INTO roles (name) VALUES ($1)", "Carrera "+id+" Técnico")
		role = publicID("roles WHERE name = $1", "Carrera "+id+" Técnico")
	}
	assign := func(s *Service) error {
		return s.AssignEmployee(t.Context(), session(rosa), ref(luis), publicID("branches WHERE name = $1", norte), role)
	}
	updateRole := func(by string, c identity.RoleChange) func(*Service) error {
		return func(s *Service) error { _, err := s.UpdateRole(t.Context(), session(by), role, c); return err }
	}
	disable := updateRole(pedro, identity.RoleChange{IsActive: ptr(false)})
	// roleState dice si el puesto sigue activo, cuántas personas lo tienen y sus permisos.
	roleState := func() (state string) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), `
			SELECT concat_ws(' ', is_active, (SELECT count(*) FROM employee_branches WHERE role_id = r.id),
				(SELECT string_agg(permission_code, ',') FROM role_permissions WHERE role_id = r.id))
			FROM roles r WHERE public_id = $1`, role).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	// El orden acordado: equipo, persona, puesto y sesiones. Al revés, dos operaciones se traban.
	t.Run("retiene el equipo antes que a la persona", func(t *testing.T) {
		reset(branches.DeviceActive)
		if err := waitsFor(t, row{"devices", device}, row{"employees", ref(ana)}, signIn(&one)); err != nil {
			t.Error(err)
		}
	})
	t.Run("retiene el equipo aunque después no lo cambie", func(t *testing.T) {
		reset(branches.DevicePending)
		if err := waitsFor(t, row{"devices", device}, row{"employees", ref(rosa)}, func(s *Service) error {
			return s.MoveDevice(t.Context(), session(rosa), device, publicID("branches WHERE name = $1", norte))
		}); !errors.Is(err, branches.ErrDeviceStatus) {
			t.Error(err)
		}
	})
	t.Run("retiene a la persona antes que el puesto", func(t *testing.T) {
		resetRole()
		if err := waitsFor(t, row{"employees", ref(luis)}, row{"roles", role}, assign); err != nil {
			t.Error(err)
		}
	})
	// Con la clave o el PIN ya comprobados: el conteo de intentos también espera por la persona.
	for name, check := range map[string]func(s *identity.Service, own identity.Session) (func(*identity.Service) error, error){
		"al ingresar": func(s *identity.Service, own identity.Session) (func(*identity.Service) error, error) {
			attempt, err := s.CheckPassword(t.Context(), ana, anaPassword)
			return func(s *identity.Service) error {
				_, err := s.OpenDeviceSession(t.Context(), attempt, own.DeviceID)
				return err
			}, err
		},
		"al volver con el PIN": func(s *identity.Service, own identity.Session) (func(*identity.Service) error, error) {
			attempt, err := s.CheckPIN(t.Context(), own.DeviceID, ana, pin)
			return func(s *identity.Service) error { _, err := s.ResumeSession(t.Context(), attempt); return err }, err
		},
		"al cambiar la clave": func(s *identity.Service, _ identity.Session) (func(*identity.Service) error, error) {
			attempt, err := s.CheckPassword(t.Context(), ana, anaPassword)
			return func(s *identity.Service) error {
				return s.ChangePassword(t.Context(), attempt, identity.Session{}, identity.Hash(dbtest.SecretHash("otra-clave")))
			}, err
		},
	} {
		t.Run(name+" retiene a la persona antes que su sesión", func(t *testing.T) {
			reset(branches.DeviceActive)
			own := openSession()
			do, err := check(identity.New(pool), own)
			if err != nil {
				t.Fatal(err)
			}
			if err := waitsFor(t, row{"employees", ref(ana)}, row{"sessions", own.PublicID}, func(*Service) error {
				return pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return do(identity.New(pool).Bind(tx)) })
			}); err != nil {
				t.Error(err)
			}
		})
	}
	t.Run("desactivar un puesto mientras se lo dan a alguien se rechaza", func(t *testing.T) {
		resetRole()
		assignErr, disableErr := race(t, pool, assign, disable)
		if state := roleState(); assignErr != nil || !errors.Is(disableErr, identity.ErrRoleInUse) || state != "t 1" {
			t.Errorf("darlo: %v, desactivarlo: %v, quedó %s", assignErr, disableErr, state)
		}
	})
	t.Run("dar un puesto mientras lo desactivan se rechaza", func(t *testing.T) {
		resetRole()
		disableErr, assignErr := race(t, pool, disable, assign)
		if state := roleState(); disableErr != nil || !errors.Is(assignErr, identity.ErrRoleInactive) || state != "f 0" {
			t.Errorf("desactivarlo: %v, darlo: %v, quedó %s", disableErr, assignErr, state)
		}
	})
	t.Run("dos cambios de permisos a la vez: vale el segundo entero", func(t *testing.T) {
		resetRole()
		firstErr, secondErr := race(t, pool,
			updateRole(rosa, identity.RoleChange{Permissions: []string{revokeDevice}}), updateRole(pedro, identity.RoleChange{Permissions: []string{}}))
		if state := roleState(); firstErr != nil || secondErr != nil || state != "t 0" {
			t.Errorf("cambios: %v y %v, quedó %s", firstErr, secondErr, state)
		}
	})
	t.Run("dos puestos con el mismo nombre a la vez: vale el primero", func(t *testing.T) {
		resetRole()
		create := func(name string) func(*Service) error {
			return func(s *Service) error { _, err := s.CreateRole(t.Context(), session(rosa), name, nil); return err }
		}
		firstErr, secondErr := race(t, pool, create("Carrera "+id+" Taller"), create("CARRERA "+id+" taller"))
		if firstErr != nil || !errors.Is(secondErr, identity.ErrRoleNameTaken) {
			t.Errorf("crear: %v y %v", firstErr, secondErr)
		}
	})
}

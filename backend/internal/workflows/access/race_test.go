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

// race ejecuta first y, justo antes de que confirme, lanza second y comprueba que se queda esperándolo.
func race(t *testing.T, pool *pgxpool.Pool, first, second func(*Service) error) (error, error) {
	t.Helper()
	done := make(chan error, 1)
	launched := false
	firstErr := first(raceService(pool, func(pid uint32) {
		launched = true
		go func() { done <- second(raceService(pool, nil)) }()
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
	}))
	if !launched {
		t.Fatalf("la primera operación no llegó a confirmar: %v", firstErr)
	}
	select {
	case secondErr := <-done:
		return firstErr, secondErr
	case <-time.After(10 * time.Second):
		t.Fatal("la segunda operación no terminó")
		return nil, nil
	}
}

func TestRaces(t *testing.T) {
	pool := dbtest.Pool(t)
	// Lo creado lleva este nombre, para borrarlo al terminar.
	id := uuid.NewString()[:8]
	centro, norte, code := "Carrera "+id+" Centro", "Carrera "+id+" Norte", "Z"+strings.ToUpper(id[:5])
	ana, luis, rosa := "carrera."+id+".ana", "carrera."+id+".luis", "carrera."+id+".rosa"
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
		exec("INSERT INTO employees (full_name, username, password_hash, pin_hash, is_owner) VALUES ('Ana', $1, $4, $5, false), ('Luis', $2, $4, $5, false), ('Rosa', $3, $4, $5, true)",
			ana, luis, rosa, dbtest.SecretHash(anaPassword), dbtest.SecretHash(pin))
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
}

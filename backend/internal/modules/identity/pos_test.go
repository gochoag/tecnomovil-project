package identity

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

const anaPIN = "2580"

func setupPOS(t *testing.T) fixture {
	t.Helper()
	f := setup(t)
	f.exec("UPDATE employees SET pin_hash = $2 WHERE id = $1", f.ana, dbtest.SecretHash(anaPIN))
	return f
}

func (f fixture) openOn(device int64) OpenedSession {
	f.t.Helper()
	opened, err := f.OpenDeviceSession(f.t.Context(), f.try(anaPassword, nil), device)
	if err != nil {
		f.t.Fatal(err)
	}
	return opened
}

func (f fixture) isOpenOnPOS(o OpenedSession) bool {
	f.t.Helper()
	_, err := f.DeviceSession(f.t.Context(), o.Token)
	if err != nil && !errors.Is(err, ErrNoSession) {
		f.t.Fatal(err)
	}
	return err == nil
}

// tryPIN prueba un PIN de Ana en la PC y exige el error indicado.
func (f fixture) tryPIN(pin string, want error) PINAttempt {
	f.t.Helper()
	attempt, err := f.CheckPIN(f.t.Context(), f.pc, " Prueba.ANA ", pin)
	if !errors.Is(err, want) {
		f.t.Fatalf("CheckPIN(%q) = %v, se esperaba %v", pin, err, want)
	}
	return attempt
}

func TestDeviceSession(t *testing.T) {
	f := setupPOS(t)
	opened := f.openOn(f.pc)
	session, err := f.DeviceSession(t.Context(), opened.Token)
	if err != nil {
		t.Fatal(err)
	}
	if session.EmployeeID != f.ana || session.PublicID != opened.PublicID || session.DeviceID != f.pc || session.Username != anaUser || !session.HasPIN {
		t.Errorf("sesión = %+v", session)
	}
	var valid time.Duration
	f.scan(&valid, "SELECT expires_at - created_at FROM sessions WHERE id = $1", session.ID)
	if valid != 12*time.Hour {
		t.Errorf("dura %v, se esperaban 12 horas", valid)
	}
	if web := f.open(); f.isOpen(opened) || f.isOpenOnPOS(web) {
		t.Error("el token del POS sirve en la web, o el de la web en el POS")
	}

	// Ingresar otra vez reemplaza la del mismo equipo y no toca las demás.
	celular, web := f.openOn(f.celular), f.open()
	again := f.openOn(f.pc)
	if f.isOpenOnPOS(opened) || !f.isOpenOnPOS(again) || !f.isOpenOnPOS(celular) || !f.isOpen(web) {
		t.Error("al ingresar otra vez en la PC se esperaba cerrar solo la sesión anterior de la PC")
	}
	f.exec("INSERT INTO employees (full_name, username, password_hash) VALUES ('Luis', 'prueba.luis', $1)", dbtest.SecretHash("la-clave-de-luis"))
	attempt, err := f.CheckPassword(t.Context(), "prueba.luis", "la-clave-de-luis")
	if err != nil {
		t.Fatal(err)
	}
	luis, err := f.OpenDeviceSession(t.Context(), attempt, f.pc)
	if err != nil {
		t.Fatal(err)
	}
	if !f.isOpenOnPOS(again) || !f.isOpenOnPOS(luis) {
		t.Error("el ingreso de Luis cerró la sesión de Ana: no podría volver con su PIN")
	}

	// Bloquear la PC cierra las dos de la PC.
	f.exec("UPDATE sessions SET revoked_at = now() - interval '1 day' WHERE public_id = $1", opened.PublicID)
	if err := f.CloseDeviceSessions(t.Context(), f.pc); err != nil {
		t.Fatal(err)
	}
	if f.isOpenOnPOS(again) || f.isOpenOnPOS(luis) || !f.isOpenOnPOS(celular) || !f.isOpen(web) {
		t.Error("CloseDeviceSessions debe cerrar todas las sesiones de ese equipo y ninguna otra")
	}
	var keepsItsTime bool
	f.scan(&keepsItsTime, "SELECT revoked_at = now() - interval '1 day' FROM sessions WHERE public_id = $1", opened.PublicID)
	if !keepsItsTime {
		t.Error("cambió la hora de cierre de una sesión que ya estaba cerrada")
	}
}

func TestResumeSession(t *testing.T) {
	f := setupPOS(t)
	opened := f.openOn(f.pc)
	// Ingresó con su clave hace 11 horas.
	f.exec("UPDATE sessions SET created_at = created_at - interval '11 hours', expires_at = expires_at - interval '11 hours' WHERE public_id = $1", opened.PublicID)
	resumed, err := f.ResumeSession(t.Context(), f.tryPIN(anaPIN, nil))
	if err != nil {
		t.Fatal(err)
	}
	if resumed.PublicID != opened.PublicID || resumed.Token == opened.Token || !resumed.ExpiresAt.Equal(opened.ExpiresAt.Add(-11*time.Hour)) {
		t.Errorf("retomada = %+v, original = %+v: se esperaba la misma sesión con otro token y sin alargarla", resumed, opened)
	}
	if f.isOpenOnPOS(opened) || !f.isOpenOnPOS(resumed) {
		t.Error("solo debe servir el token nuevo")
	}
	// Una hora después, el PIN ya no basta aunque se haya usado hace poco.
	f.exec("UPDATE sessions SET created_at = created_at - interval '1 hour', expires_at = expires_at - interval '1 hour' WHERE public_id = $1", opened.PublicID)
	f.tryPIN(anaPIN, ErrPasswordRequired)
}

// El PIN solo le sirve a quien ingresó con su clave en ese equipo, y preguntar por otra persona no gasta sus intentos.
func TestCheckPINWho(t *testing.T) {
	for _, tt := range []struct {
		name string
		sql  string
		want error
	}{
		{"con sesión en la PC", "", nil},
		{"sesión en otro equipo", "UPDATE sessions SET device_id = (SELECT id FROM devices WHERE code = 'ZZI2') WHERE employee_id = $1", ErrPasswordRequired},
		{"sesión en la web", "UPDATE sessions SET device_id = NULL WHERE employee_id = $1", ErrPasswordRequired},
		{"sesión cerrada", "UPDATE sessions SET revoked_at = now() WHERE employee_id = $1", ErrPasswordRequired},
		{"sesión vencida", "UPDATE sessions SET created_at = now() - interval '12 hours', expires_at = now() WHERE employee_id = $1", ErrPasswordRequired},
		{"sesión de otra persona", `WITH luis AS (INSERT INTO employees (full_name, username, password_hash) VALUES ('Luis', 'prueba.luis', 'x') RETURNING id)
			UPDATE sessions SET employee_id = luis.id FROM luis WHERE employee_id = $1`, ErrPasswordRequired},
		{"sin PIN", "UPDATE employees SET pin_hash = NULL WHERE id = $1", ErrPasswordRequired},
		{"dada de baja", "UPDATE employees SET is_active = false WHERE id = $1", ErrPasswordRequired},
		{"PIN bloqueado", "UPDATE employees SET pin_failed_attempts = 5, pin_locked_until = now() + interval '1 second' WHERE id = $1", ErrNoAttempts},
		{"clave bloqueada", "UPDATE employees SET failed_attempts = 5, locked_until = now() + interval '1 hour' WHERE id = $1", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := setupPOS(t)
			f.openOn(f.pc)
			if tt.sql != "" {
				f.exec(tt.sql, f.ana)
			}
			var before, after int
			f.scan(&before, "SELECT pin_failed_attempts FROM employees WHERE id = $1", f.ana)
			attempt := f.tryPIN(anaPIN, tt.want)
			f.scan(&after, "SELECT pin_failed_attempts FROM employees WHERE id = $1", f.ana)
			if counted := after != before; counted != (tt.want == nil) {
				t.Errorf("fallos: %d antes, %d después", before, after)
			}
			if known := attempt.EmployeeID == f.ana; known != (tt.want != ErrPasswordRequired) {
				t.Errorf("intento = %+v", attempt)
			}
		})
	}
	f := setupPOS(t)
	for _, username := range []string{"prueba.nadie", "", "prueba\x00ana"} {
		if _, err := f.CheckPIN(t.Context(), f.pc, username, anaPIN); !errors.Is(err, ErrPasswordRequired) {
			t.Errorf("usuario %q: %v", username, err)
		}
	}
}

func TestPINLockout(t *testing.T) {
	f := setupPOS(t)
	f.openOn(f.pc)
	resume := func() {
		t.Helper()
		if _, err := f.ResumeSession(t.Context(), f.tryPIN(anaPIN, nil)); err != nil {
			t.Fatal(err)
		}
	}
	// El quinto intento todavía vale, y acertar devuelve los cinco.
	for range 4 {
		f.tryPIN("1470", ErrWrongPIN)
	}
	resume()
	for range 5 {
		if a := f.tryPIN("1470", ErrWrongPIN); a.EmployeeID != f.ana {
			t.Fatalf("intento contado contra %d, se esperaba %d", a.EmployeeID, f.ana)
		}
	}
	f.tryPIN(anaPIN, ErrNoAttempts)

	var lock time.Duration
	f.scan(&lock, "SELECT pin_locked_until - now() FROM employees WHERE id = $1", f.ana)
	if lock != 15*time.Minute {
		t.Errorf("bloqueo de %v, se esperaban 15 minutos", lock)
	}
	var passwordIsFree bool
	f.scan(&passwordIsFree, "SELECT failed_attempts = 0 AND locked_until IS NULL FROM employees WHERE id = $1", f.ana)
	if !passwordIsFree {
		t.Error("fallar el PIN en la caja también cuenta contra la clave")
	}
	// Ingresar con la clave sigue sirviendo, y no regala otros cinco intentos de PIN.
	f.openOn(f.pc)
	f.tryPIN(anaPIN, ErrNoAttempts)

	// Al vencer el bloqueo hay cinco intentos nuevos, no uno.
	f.exec("UPDATE employees SET pin_locked_until = now() WHERE id = $1", f.ana)
	for range 4 {
		f.tryPIN("1470", ErrWrongPIN)
	}
	resume()
	var clean bool
	f.scan(&clean, "SELECT pin_failed_attempts = 0 AND pin_locked_until IS NULL FROM employees WHERE id = $1", f.ana)
	if !clean {
		t.Error("la persona queda con intentos contados o bloqueada")
	}
}

// Entre comprobar el PIN y usarlo, otra transacción pudo cambiarlo, dar de baja a la persona o cerrar su sesión.
func TestStalePINAttempt(t *testing.T) {
	for _, tt := range []struct {
		name, sql string
		want      error
	}{
		{"PIN cambiado", "UPDATE employees SET pin_hash = 'otro' WHERE id = $1", ErrWrongPIN},
		{"persona dada de baja", "UPDATE employees SET is_active = false WHERE id = $1", ErrWrongPIN},
		{"sesión cerrada", "UPDATE sessions SET revoked_at = now() WHERE employee_id = $1", ErrPasswordRequired},
		{"sesión vencida", "UPDATE sessions SET created_at = now() - interval '12 hours', expires_at = now() WHERE employee_id = $1", ErrPasswordRequired},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := setupPOS(t)
			f.openOn(f.pc)
			good := f.tryPIN(anaPIN, nil)
			bad := f.tryPIN("1470", ErrWrongPIN)
			if _, err := f.ResumeSession(t.Context(), bad); !errors.Is(err, ErrWrongPIN) {
				t.Errorf("con un PIN rechazado: %v", err)
			}
			f.exec(tt.sql, f.ana)
			if resumed, err := f.ResumeSession(t.Context(), good); !errors.Is(err, tt.want) || f.isOpenOnPOS(resumed) {
				t.Errorf("error = %v, se esperaba %v; sesión = %+v", err, tt.want, resumed)
			}
		})
	}
}

func TestAssignmentPermissions(t *testing.T) {
	f := setup(t)
	dbtest.InitialRoles(t, f.tx)
	f.exec("INSERT INTO employee_branches (employee_id, branch_id, role_id) SELECT $1, b.id, r.id FROM branches b, roles r WHERE b.name = 'Prueba Identidad' AND r.code = 'cashier'", f.ana)
	permissions := func() []string {
		t.Helper()
		list, err := f.Assignments(t.Context(), f.ana)
		if err != nil || len(list) != 1 {
			t.Fatalf("Assignments = %+v, %v", list, err)
		}
		return list[0].Permissions
	}
	if got := permissions(); !slices.Contains(got, "device.revoke") {
		t.Errorf("permisos del cajero = %v", got)
	}
	f.exec("UPDATE roles SET is_active = false WHERE code = 'cashier'")
	if got := permissions(); len(got) != 0 {
		t.Errorf("un puesto desactivado da %v", got)
	}
	all, err := f.Permissions(t.Context())
	if err != nil || !slices.Contains(all, "device.revoke") || !slices.IsSorted(all) {
		t.Errorf("Permissions = %v, %v", all, err)
	}
}

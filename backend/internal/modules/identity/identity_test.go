package identity

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

const (
	anaUser     = "prueba.ana"
	anaPassword = "la-clave-de-ana"
)

type fixture struct {
	*Service
	t           *testing.T
	tx          pgx.Tx
	ana         int64
	pc, celular int64
}

func setup(t *testing.T) fixture {
	t.Helper()
	tx := dbtest.Begin(t)
	f := fixture{Service: New(nil).Bind(tx), t: t, tx: tx}
	f.scan(&f.ana, "INSERT INTO employees (full_name, username, password_hash) VALUES ('Ana', $1, $2) RETURNING id", anaUser, dbtest.SecretHash(anaPassword))
	f.exec("INSERT INTO branches (name) VALUES ('Prueba Identidad')")
	const newDevice = "INSERT INTO devices (branch_id, code, name, platform) SELECT id, $1, 'Prueba', $2 FROM branches WHERE name = 'Prueba Identidad' RETURNING id"
	f.scan(&f.pc, newDevice, "ZZI1", "windows")
	f.scan(&f.celular, newDevice, "ZZI2", "android")
	return f
}

func (f fixture) exec(sql string, args ...any) {
	f.t.Helper()
	tag, err := f.tx.Exec(f.t.Context(), sql, args...)
	if err != nil || tag.RowsAffected() == 0 {
		f.t.Fatalf("%d filas: %s: %v", tag.RowsAffected(), sql, err)
	}
}

func (f fixture) scan(dest any, sql string, args ...any) {
	f.t.Helper()
	if err := f.tx.QueryRow(f.t.Context(), sql, args...).Scan(dest); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// try comprueba la clave de Ana y exige el error indicado.
func (f fixture) try(password string, want error) Attempt {
	f.t.Helper()
	attempt, err := f.CheckPassword(f.t.Context(), anaUser, password)
	if !errors.Is(err, want) {
		f.t.Fatalf("CheckPassword(%q) = %v, se esperaba %v", password, err, want)
	}
	return attempt
}

func (f fixture) open() OpenedSession {
	f.t.Helper()
	opened, err := f.OpenWebSession(f.t.Context(), f.try(anaPassword, nil))
	if err != nil {
		f.t.Fatal(err)
	}
	return opened
}

func (f fixture) isOpen(o OpenedSession) bool {
	f.t.Helper()
	_, err := f.WebSession(f.t.Context(), o.Token)
	if err != nil && !errors.Is(err, ErrNoSession) {
		f.t.Fatal(err)
	}
	return err == nil
}

func TestNormalizeProfile(t *testing.T) {
	tests := []struct {
		name     string
		in, want Profile
		err      error
	}{
		{"limpia espacios y mayúsculas", Profile{"  María   José ", " Maria.J ", " mj@tienda.ec "}, Profile{"María José", "maria.j", "mj@tienda.ec"}, nil},
		{"el correo es opcional", Profile{"Ana", "ana", ""}, Profile{"Ana", "ana", ""}, nil},
		{"nombre de 120 caracteres", Profile{strings.Repeat("ñ", 120), "ana", ""}, Profile{strings.Repeat("ñ", 120), "ana", ""}, nil},
		{"nombre de 121 caracteres", Profile{strings.Repeat("ñ", 121), "ana", ""}, Profile{}, ErrInvalidName},
		{"nombre con un carácter nulo", Profile{"A\x00na", "ana", ""}, Profile{}, ErrInvalidName},
		{"nombre en blanco", Profile{"   ", "ana", ""}, Profile{}, ErrInvalidName},
		{"usuario de 2 caracteres", Profile{"Ana", "an", ""}, Profile{}, ErrInvalidUsername},
		{"usuario de 41 caracteres", Profile{"Ana", strings.Repeat("a", 41), ""}, Profile{}, ErrInvalidUsername},
		{"usuario con tilde", Profile{"Ana", "aná", ""}, Profile{}, ErrInvalidUsername},
		{"usuario con espacio", Profile{"Ana", "ana maria", ""}, Profile{}, ErrInvalidUsername},
		{"correo sin dominio", Profile{"Ana", "ana", "ana"}, Profile{}, ErrInvalidEmail},
		{"correo de 254 caracteres", Profile{"Ana", "ana", strings.Repeat("a", 243) + "@tienda.com"}, Profile{"Ana", "ana", strings.Repeat("a", 243) + "@tienda.com"}, nil},
		{"correo de 255 caracteres", Profile{"Ana", "ana", strings.Repeat("a", 244) + "@tienda.com"}, Profile{}, ErrInvalidEmail},
		{"correo con un carácter nulo", Profile{"Ana", "ana", "a\x00na@tienda.ec"}, Profile{}, ErrInvalidEmail},
		{"correo con un salto de línea", Profile{"Ana", "ana", "ana@tienda.ec\nBcc: otro@tienda.ec"}, Profile{}, ErrInvalidEmail},
		{"correo con nombre", Profile{"Ana", "ana", "Ana <ana@tienda.ec>"}, Profile{}, ErrInvalidEmail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.in.Normalize()
			if !errors.Is(err, tt.err) || err == nil && got != tt.want {
				t.Errorf("Normalize() = %+v, %v; se esperaba %+v, %v", got, err, tt.want, tt.err)
			}
		})
	}
}

func TestNewSecrets(t *testing.T) {
	for password, want := range map[string]error{
		"123456789":              ErrWeakPassword,
		"ñandúñandú":             nil,
		strings.Repeat("ñ", 128): nil,
		strings.Repeat("a", 129): ErrWeakPassword,
	} {
		if _, err := HashPassword(t.Context(), password); !errors.Is(err, want) {
			t.Errorf("HashPassword(%q) = %v, se esperaba %v", password, err, want)
		}
	}
	for pin, want := range map[string]error{
		"2580": nil, "1235": nil, "0001": nil, "9012": nil,
		"0000": ErrWeakPIN, "7777": ErrWeakPIN,
		"1234": ErrWeakPIN, "0123": ErrWeakPIN, "6789": ErrWeakPIN,
		"4321": ErrWeakPIN, "3210": ErrWeakPIN, "9876": ErrWeakPIN,
		"": ErrWeakPIN, "258": ErrWeakPIN, "25801": ErrWeakPIN, "25a0": ErrWeakPIN, "-258": ErrWeakPIN, "ññ": ErrWeakPIN,
	} {
		if _, err := HashPIN(t.Context(), pin); !errors.Is(err, want) {
			t.Errorf("HashPIN(%q) = %v, se esperaba %v", pin, err, want)
		}
	}
}

func TestHash(t *testing.T) {
	ctx := t.Context()
	first, err := HashPassword(ctx, anaPassword)
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashPassword(ctx, anaPassword)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Error("la misma clave dio dos veces la misma huella: falta la sal")
	}
	if !strings.HasPrefix(string(first), "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("huella = %q, se esperaban los parámetros de OWASP", first)
	}
	// Una huella guardada con parámetros anteriores sigue sirviendo.
	old := Hash(dbtest.SecretHash(anaPassword))

	for name, hash := range map[string]Hash{"actual": first, "con otros parámetros": old} {
		if ok, err := hash.matches(ctx, anaPassword); err != nil || !ok {
			t.Errorf("%s: la clave correcta dio %v, %v", name, ok, err)
		}
		if ok, err := hash.matches(ctx, anaPassword+" "); err != nil || ok {
			t.Errorf("%s: otra clave dio %v, %v", name, ok, err)
		}
	}
	for _, broken := range []Hash{"", "x", "$argon2id$v=19$m=19456,t=2,p=1$", "$argon2id$v=19$m=19456,t=2,p=1$*$*"} {
		if ok, _ := broken.matches(ctx, ""); ok {
			t.Errorf("la huella dañada %q aceptó una clave", broken)
		}
	}
}

func TestLockout(t *testing.T) {
	f := setup(t)

	// Una clave correcta antes del quinto fallo devuelve los cinco intentos.
	for range 4 {
		f.try("otra-clave", ErrWrongPassword)
	}
	f.open()
	for range 5 {
		if a := f.try("otra-clave", ErrWrongPassword); a.EmployeeID != f.ana {
			t.Fatalf("intento contado contra %d, se esperaba %d", a.EmployeeID, f.ana)
		}
	}
	f.try(anaPassword, ErrNoAttempts)

	var lock time.Duration
	f.scan(&lock, "SELECT locked_until - now() FROM employees WHERE id = $1", f.ana)
	if lock != 15*time.Minute {
		t.Errorf("bloqueo de %v, se esperaban 15 minutos", lock)
	}
	var pinIsFree bool
	f.scan(&pinIsFree, "SELECT pin_failed_attempts = 0 AND pin_locked_until IS NULL FROM employees WHERE id = $1", f.ana)
	if !pinIsFree {
		t.Error("fallar la clave en la web también cuenta contra el PIN de la caja")
	}

	// Al vencer el bloqueo hay cinco intentos nuevos, no uno.
	f.exec("UPDATE employees SET locked_until = now() WHERE id = $1", f.ana)
	for range 4 {
		f.try("otra-clave", ErrWrongPassword)
	}
	f.try(anaPassword, nil)
}

// El quinto intento es válido aunque deje la cuenta bloqueada mientras se comprueba: usarlo la desbloquea.
func TestFifthAttemptCanSucceed(t *testing.T) {
	for name, use := range attemptUses(t) {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			for range 4 {
				f.try("otra-clave", ErrWrongPassword)
			}
			if err := use(f, f.try(anaPassword, nil)); err != nil {
				t.Fatal(err)
			}
			var clean bool
			f.scan(&clean, "SELECT failed_attempts = 0 AND locked_until IS NULL FROM employees WHERE id = $1", f.ana)
			if !clean {
				t.Error("la persona queda con intentos contados o bloqueada")
			}
		})
	}
}

// attemptUses son las operaciones que gastan un intento aceptado.
func attemptUses(t *testing.T) map[string]func(fixture, Attempt) error {
	return map[string]func(fixture, Attempt) error{
		"abrir sesión": func(f fixture, a Attempt) error {
			_, err := f.OpenWebSession(t.Context(), a)
			return err
		},
		"abrir sesión en el POS": func(f fixture, a Attempt) error {
			_, err := f.OpenDeviceSession(t.Context(), a, f.pc)
			return err
		},
		"aceptar la clave": func(f fixture, a Attempt) error { return f.AcceptPassword(t.Context(), a) },
		"cambiar clave":    func(f fixture, a Attempt) error { return f.ChangePassword(t.Context(), a, Session{}, "nueva") },
		"cambiar PIN":      func(f fixture, a Attempt) error { return f.ChangePIN(t.Context(), a, "nuevo") },
	}
}

func TestLockoutUnderConcurrency(t *testing.T) {
	pool := dbtest.Pool(t)
	name := "prueba." + uuid.NewString()[:8]
	// Con una sesión en un equipo, para probar también el PIN.
	for _, sql := range []string{
		"INSERT INTO employees (full_name, username, password_hash, pin_hash) VALUES ('Ana', $1, $2, $2)",
		"INSERT INTO branches (name) SELECT $1 WHERE $2 <> ''",
		"INSERT INTO devices (branch_id, code, name, platform) SELECT id, 'Z' || upper(right($1, 5)), $1, 'windows' FROM branches WHERE name = $1 AND $2 <> ''",
		`INSERT INTO sessions (token_hash, employee_id, device_id, expires_at)
			SELECT sha256(convert_to($1, 'UTF8')), e.id, d.id, now() + interval '1 hour' FROM employees e, devices d WHERE e.username = $1 AND d.name = $1 AND $2 <> ''`,
	} {
		if tag, err := pool.Exec(t.Context(), sql, name, dbtest.SecretHash(anaPassword)); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("%s: %v, %v", sql, tag, err)
		}
	}
	t.Cleanup(func() {
		for _, sql := range []string{
			"DELETE FROM sessions WHERE employee_id = (SELECT id FROM employees WHERE username = $1)",
			"DELETE FROM employees WHERE username = $1", "DELETE FROM devices WHERE name = $1", "DELETE FROM branches WHERE name = $1",
		} {
			if _, err := pool.Exec(context.Background(), sql, name); err != nil {
				t.Error(err)
			}
		}
	})
	var device int64
	if err := pool.QueryRow(t.Context(), "SELECT id FROM devices WHERE name = $1", name).Scan(&device); err != nil {
		t.Fatal(err)
	}

	// Con las conexiones ya abiertas. Si no, la primera atiende casi todo en serie mientras las demás conectan.
	var wg sync.WaitGroup
	conns := make([]*pgxpool.Conn, pool.Config().MaxConns)
	for i := range conns {
		wg.Go(func() {
			var err error
			if conns[i], err = pool.Acquire(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, conn := range conns {
		if conn != nil {
			conn.Release()
		}
	}

	for _, tt := range []struct {
		name  string
		wrong error
		check func() error
	}{
		{"clave", ErrWrongPassword, func() error {
			_, err := New(pool).CheckPassword(t.Context(), name, "otra-clave")
			return err
		}},
		{"PIN", ErrWrongPIN, func() error {
			_, err := New(pool).CheckPIN(t.Context(), device, name, "1470")
			return err
		}},
	} {
		const attempts = 20
		results := make(chan error, attempts)
		for range attempts {
			wg.Go(func() { results <- tt.check() })
		}
		wg.Wait()
		close(results)
		checked := 0
		for err := range results {
			if errors.Is(err, tt.wrong) {
				checked++
			} else if !errors.Is(err, ErrNoAttempts) {
				t.Errorf("%s: %v", tt.name, err)
			}
		}
		if checked != 5 {
			t.Errorf("%s: se comprobaron %d a la vez, se esperaban 5", tt.name, checked)
		}
	}
}

// Con el cupo de huellas lleno se espera. También con un usuario que no existe: si no calculara la suya,
// el tiempo de respuesta lo delataría.
func TestHashingIsLimited(t *testing.T) {
	f := setup(t)
	for range 4 {
		hashing <- struct{}{}
	}
	defer func() {
		for range 4 {
			<-hashing
		}
	}()
	for name, do := range map[string]func(context.Context) error{
		"quinta huella a la vez": func(ctx context.Context) error { _, err := HashPassword(ctx, anaPassword); return err },
		"usuario no válido":      func(ctx context.Context) error { _, err := f.CheckPassword(ctx, "x", anaPassword); return err },
		"usuario que no existe": func(ctx context.Context) error {
			_, err := f.CheckPassword(ctx, "prueba.nadie", anaPassword)
			return err
		},
	} {
		// Alcanza para consultar la base antes de esperar el cupo.
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		if err := do(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: %v, se esperaba que aguardara su cupo", name, err)
		}
		cancel()
	}
}

func TestCheckPasswordWho(t *testing.T) {
	f := setup(t)
	f.exec("INSERT INTO employees (full_name, username, password_hash, is_active) VALUES ('Luis', 'prueba.luis', $1, false)", dbtest.SecretHash(anaPassword))
	for _, tt := range []struct {
		name, username string
		want           error
	}{
		{"mayúsculas y espacios", " Prueba.ANA ", nil},
		{"persona dada de baja", "prueba.luis", ErrNoAttempts},
		{"usuario que no existe", "prueba.nadie", ErrNoAttempts},
		{"usuario vacío", "", ErrNoAttempts},
		{"carácter nulo, que PostgreSQL no admite", "prueba\x00ana", ErrNoAttempts},
	} {
		t.Run(tt.name, func(t *testing.T) {
			attempt, err := f.CheckPassword(t.Context(), tt.username, anaPassword)
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, se esperaba %v", err, tt.want)
			}
			if tt.want != nil && attempt != (Attempt{}) {
				t.Errorf("intento = %+v, se esperaba vacío", attempt)
			}
		})
	}
}

// Entre comprobar la clave y usarla, otra transacción pudo cambiarla o dar de baja a la persona.
func TestStaleAttempt(t *testing.T) {
	uses := attemptUses(t)
	f := setup(t)
	good := f.try(anaPassword, nil)
	bad := f.try("otra-clave", ErrWrongPassword)
	for name, use := range uses {
		if err := use(f, bad); !errors.Is(err, ErrWrongPassword) {
			t.Errorf("%s con una clave rechazada: %v", name, err)
		}
	}
	f.exec("UPDATE employees SET is_active = false WHERE id = $1", f.ana)
	for name, use := range uses {
		if err := use(f, good); !errors.Is(err, ErrWrongPassword) {
			t.Errorf("%s tras la baja: %v", name, err)
		}
	}
	f.exec("UPDATE employees SET is_active = true, password_hash = 'otra' WHERE id = $1", f.ana)
	for name, use := range uses {
		if err := use(f, good); !errors.Is(err, ErrWrongPassword) {
			t.Errorf("%s con la clave anterior: %v", name, err)
		}
	}
}

func TestWebSession(t *testing.T) {
	f := setup(t)
	opened := f.open()
	session, err := f.WebSession(t.Context(), opened.Token)
	if err != nil {
		t.Fatal(err)
	}
	if session.EmployeeID != f.ana || session.PublicID != opened.PublicID || session.Username != anaUser ||
		session.IsOwner || session.HasPIN || session.MustChangePassword {
		t.Errorf("sesión = %+v", session)
	}

	var valid time.Duration
	var isHashed bool
	f.scan(&valid, "SELECT expires_at - created_at FROM sessions WHERE id = $1", session.ID)
	f.scan(&isHashed, "SELECT token_hash = sha256(convert_to($2, 'UTF8')) FROM sessions WHERE id = $1", session.ID, opened.Token)
	if valid != 7*24*time.Hour {
		t.Errorf("la sesión dura %v, se esperaban 7 días", valid)
	}
	if !isHashed {
		t.Error("la base no guarda la huella SHA-256 del token")
	}
	// 26 caracteres en base32 son 130 bits al azar.
	if again := f.open(); len(opened.Token) != 26 || again.Token == opened.Token || !f.isOpen(opened) {
		t.Error("ingresar en otro equipo debe abrir otra sesión, con otro token de 26 caracteres, y conservar la primera")
	}

	for _, tt := range []struct{ name, sql string }{
		{"vencida", "UPDATE sessions SET created_at = now() - interval '7 days', expires_at = now() WHERE id = $1"},
		{"cerrada", "UPDATE sessions SET revoked_at = now() WHERE id = $1"},
		{"de una persona dada de baja", "UPDATE employees SET is_active = false WHERE id = (SELECT employee_id FROM sessions WHERE id = $1)"},
		{"de un equipo del POS", "UPDATE sessions SET device_id = (SELECT id FROM devices WHERE code = 'ZZI1') WHERE id = $1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sp, err := f.tx.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer sp.Rollback(t.Context())
			if tag, err := sp.Exec(t.Context(), tt.sql, session.ID); err != nil || tag.RowsAffected() != 1 {
				t.Fatalf("%v, %v", tag, err)
			}
			if f.isOpen(opened) {
				t.Error("la sesión sigue sirviendo")
			}
		})
	}
	for _, token := range []string{"", "x", strings.ToLower(opened.Token)} {
		if _, err := f.WebSession(t.Context(), token); !errors.Is(err, ErrNoSession) {
			t.Errorf("token %q: %v", token, err)
		}
	}
	if err := f.CloseSession(t.Context(), session.ID); err != nil || f.isOpen(opened) {
		t.Errorf("CloseSession: %v, sigue abierta: %v", err, f.isOpen(opened))
	}
	if err := f.CloseSession(t.Context(), session.ID); !errors.Is(err, ErrNoSession) {
		t.Errorf("cerrar dos veces: %v", err)
	}
}

func TestTemporaryPassword(t *testing.T) {
	f := setup(t)
	closed := f.open()
	f.exec("UPDATE sessions SET revoked_at = now() - interval '1 day' WHERE public_id = $1", closed.PublicID)
	before := f.open()
	for range 5 {
		f.try("otra-clave", ErrWrongPassword)
	}

	temporary, hash, err := NewTemporaryPassword(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if another, _, err := NewTemporaryPassword(t.Context()); err != nil || another == temporary || len(temporary) < 10 {
		t.Errorf("claves temporales %q y %q, %v: deben ser distintas y de 10 caracteres o más", temporary, another, err)
	}
	if _, err := f.SetTemporaryPassword(t.Context(), " Prueba.ANA ", hash); err != nil {
		t.Fatal(err)
	}
	var keepsItsTime bool
	f.scan(&keepsItsTime, "SELECT revoked_at = now() - interval '1 day' FROM sessions WHERE public_id = $1", closed.PublicID)
	if !keepsItsTime {
		t.Error("cambió la hora de cierre de una sesión que ya estaba cerrada")
	}
	if f.isOpen(before) {
		t.Error("la sesión anterior sigue abierta")
	}
	f.try(anaPassword, ErrWrongPassword)
	// Además desbloquea.
	current, err := f.OpenWebSession(t.Context(), f.try(temporary, nil))
	if err != nil {
		t.Fatal(err)
	}
	session, err := f.WebSession(t.Context(), current.Token)
	if err != nil || !session.MustChangePassword {
		t.Fatalf("sesión = %+v, %v; debe exigir el cambio de clave", session, err)
	}

	var valid time.Duration
	f.scan(&valid, "SELECT temporary_password_expires_at - now() FROM employees WHERE id = $1", f.ana)
	if valid != 24*time.Hour {
		t.Errorf("la clave temporal dura %v, se esperaban 24 horas", valid)
	}
	f.exec("UPDATE employees SET temporary_password_expires_at = now() WHERE id = $1", f.ana)
	f.try(temporary, ErrWrongPassword)
	// La sesión dura más que la clave temporal: vencida, sigue exigiendo el cambio.
	if session, err := f.WebSession(t.Context(), current.Token); err != nil || !session.MustChangePassword {
		t.Errorf("sesión = %+v, %v; debe exigir el cambio aunque la clave ya venciera", session, err)
	}
	f.exec("UPDATE employees SET temporary_password_expires_at = now() + interval '1 minute' WHERE id = $1", f.ana)

	other, err := f.OpenWebSession(t.Context(), f.try(temporary, nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ChangePassword(t.Context(), f.try(temporary, nil), session, Hash(dbtest.SecretHash("clave-definitiva"))); err != nil {
		t.Fatal(err)
	}
	if session, err = f.WebSession(t.Context(), current.Token); err != nil || session.MustChangePassword {
		t.Errorf("tras el cambio: %+v, %v", session, err)
	}
	if f.isOpen(other) {
		t.Error("cambiar la clave debe cerrar las demás sesiones")
	}
	f.try(temporary, ErrWrongPassword)
	f.try("clave-definitiva", nil)

	f.exec("UPDATE employees SET is_active = false WHERE id = $1", f.ana)
	for _, username := range []string{anaUser, "prueba.nadie"} {
		if _, err := f.SetTemporaryPassword(t.Context(), username, hash); !errors.Is(err, ErrEmployeeNotFound) {
			t.Errorf("clave temporal para %q: %v", username, err)
		}
	}
}

// Las sesiones de otras personas no se tocan.
func TestOthersKeepTheirSessions(t *testing.T) {
	f := setup(t)
	f.exec("INSERT INTO employees (full_name, username, password_hash) VALUES ('Luis', 'prueba.luis', $1)", dbtest.SecretHash("la-clave-de-luis"))
	attempt, err := f.CheckPassword(t.Context(), "prueba.luis", "la-clave-de-luis")
	if err != nil {
		t.Fatal(err)
	}
	luis, err := f.OpenWebSession(t.Context(), attempt)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ChangePassword(t.Context(), f.try(anaPassword, nil), Session{}, "nueva"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SetTemporaryPassword(t.Context(), anaUser, "temporal"); err != nil {
		t.Fatal(err)
	}
	if !f.isOpen(luis) {
		t.Error("se cerró la sesión de Luis")
	}
}

func TestChangePIN(t *testing.T) {
	f := setup(t)
	f.exec("UPDATE employees SET pin_failed_attempts = 5, pin_locked_until = now() + interval '1 hour' WHERE id = $1", f.ana)
	opened := f.open()
	hash, err := HashPIN(t.Context(), "2580")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ChangePIN(t.Context(), f.try(anaPassword, nil), hash); err != nil {
		t.Fatal(err)
	}
	var stored Hash
	var unlocked bool
	f.scan(&stored, "SELECT pin_hash FROM employees WHERE id = $1", f.ana)
	f.scan(&unlocked, "SELECT pin_failed_attempts = 0 AND pin_locked_until IS NULL FROM employees WHERE id = $1", f.ana)
	if ok, err := stored.matches(t.Context(), "2580"); err != nil || !ok || !unlocked {
		t.Errorf("PIN guardado: %v, %v; desbloqueado: %v", ok, err, unlocked)
	}
	if session, err := f.WebSession(t.Context(), opened.Token); err != nil || !session.HasPIN {
		t.Errorf("sesión = %+v, %v; debe seguir abierta y con PIN", session, err)
	}
}

func TestCreateOwner(t *testing.T) {
	f := setup(t)
	hash := Hash(dbtest.SecretHash("la-clave-de-rosa"))
	if _, err := f.CreateOwner(t.Context(), Profile{"Rosa", "Prueba.Rosa", "Rosa.Prueba@tienda.ec"}, hash); err != nil {
		t.Fatal(err)
	}
	attempt, err := f.CheckPassword(t.Context(), "prueba.rosa", "la-clave-de-rosa")
	if err != nil {
		t.Fatal(err)
	}
	opened, err := f.OpenWebSession(t.Context(), attempt)
	if err != nil {
		t.Fatal(err)
	}
	if session, err := f.WebSession(t.Context(), opened.Token); err != nil || !session.IsOwner || session.MustChangePassword {
		t.Errorf("sesión = %+v, %v; debe ser de una dueña con su clave definitiva", session, err)
	}

	for _, tt := range []struct {
		name  string
		owner Profile
		want  error
	}{
		{"usuario repetido", Profile{"Otra", "prueba.ROSA", ""}, ErrUsernameTaken},
		{"correo repetido con otras mayúsculas", Profile{"Otra", "prueba.otra", "rosa.prueba@TIENDA.ec"}, ErrEmailTaken},
		{"datos no válidos", Profile{"Otra", "x", ""}, ErrInvalidUsername},
		{"dos personas sin correo", Profile{"Otra", "prueba.otra", ""}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sp, err := f.tx.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer sp.Rollback(t.Context())
			if _, err := New(nil).Bind(sp).CreateOwner(t.Context(), tt.owner, hash); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, se esperaba %v", err, tt.want)
			}
		})
	}
}

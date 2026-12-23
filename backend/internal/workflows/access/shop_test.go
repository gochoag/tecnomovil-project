package access

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/token"
)

// shop es una tienda con dos sucursales abiertas y una cerrada. Todos usan la clave de Ana:
// Rosa es la dueña; Ana, cajera de Centro; Luis, empleado de Centro y de Norte; Nora, cajera de Norte;
// Marta, cajera de Centro y empleada de Norte; Sofía no tiene sucursal.
type shop struct{ fixture }

const pin = "2580"

func newShop(t *testing.T) shop {
	t.Helper()
	s := shop{setup(t)}
	s.exec("INSERT INTO branches (name, is_active) VALUES ('Acceso Centro', true), ('Acceso Norte', true), ('Acceso Cerrada', false)")
	s.exec(`INSERT INTO employees (full_name, username, password_hash, is_owner)
		SELECT name, 'acceso.' || name, $1, name = 'rosa' FROM unnest(ARRAY['rosa', 'luis', 'nora', 'marta', 'sofia']) AS name`, dbtest.SecretHash(anaPassword))
	s.exec(`INSERT INTO employee_branches (employee_id, branch_id, role_id)
		SELECT e.id, b.id, r.id
		FROM (VALUES ('ana', 'Centro', 'cashier'), ('luis', 'Centro', 'seller'), ('luis', 'Norte', 'seller'), ('marta', 'Centro', 'cashier'), ('marta', 'Norte', 'seller'), ('nora', 'Norte', 'cashier'), ('nora', 'Cerrada', 'cashier')) AS job (person, branch, role)
		JOIN employees e ON e.username = 'acceso.' || job.person JOIN branches b ON b.name = 'Acceso ' || job.branch JOIN roles r ON r.code = job.role`)
	return s
}

// web es la sesión web de una persona.
func (s shop) web(name string) identity.Session {
	s.t.Helper()
	session := identity.Session{Username: "acceso." + name}
	if err := s.tx.QueryRow(s.t.Context(), "SELECT id, public_id, is_owner FROM employees WHERE username = $1", session.Username).
		Scan(&session.EmployeeID, &session.EmployeePublicID, &session.IsOwner); err != nil {
		s.t.Fatal(err)
	}
	return session
}

func (s shop) branch(name string) (id uuid.UUID) {
	s.t.Helper()
	if err := s.tx.QueryRow(s.t.Context(), "SELECT public_id FROM branches WHERE name = $1", "Acceso "+name).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// device agrega un equipo. Su credencial es su código.
func (s shop) device(code, branch, platform, status string) (id uuid.UUID) {
	s.t.Helper()
	if err := s.tx.QueryRow(s.t.Context(), `INSERT INTO devices (branch_id, code, name, platform, status, credential_hash)
		SELECT id, $2, $2, $3, $4, $5 FROM branches WHERE name = $1 RETURNING public_id`,
		"Acceso "+branch, code, platform, status, token.Hash(code)).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// where dice el estado y la sucursal de un equipo.
func (s shop) where(device uuid.UUID) (state string) {
	s.t.Helper()
	if err := s.tx.QueryRow(s.t.Context(), "SELECT d.status || ' ' || replace(b.name, 'Acceso ', '') FROM devices d JOIN branches b ON b.id = d.branch_id WHERE d.public_id = $1", device).Scan(&state); err != nil {
		s.t.Fatal(err)
	}
	return state
}

func (s shop) signInPOS(code, name string) (identity.OpenedSession, identity.Session) {
	s.t.Helper()
	opened, err := s.SignInPOS(s.ctx, code, "acceso."+name, anaPassword)
	if err != nil {
		s.t.Fatalf("ingreso de %s en %s: %v", name, code, err)
	}
	session, err := s.POSSession(s.ctx, opened.Token)
	if err != nil {
		s.t.Fatal(err)
	}
	return opened, session
}

func (s shop) isOpen(o identity.OpenedSession) bool {
	s.t.Helper()
	_, err := s.POSSession(s.ctx, o.Token)
	if err != nil && !errors.Is(err, identity.ErrNoSession) {
		s.t.Fatal(err)
	}
	return err == nil
}

// failures son los intentos de clave y de PIN contados a una persona.
func (s shop) failures(name string) (n int) {
	s.t.Helper()
	if err := s.tx.QueryRow(s.t.Context(), "SELECT failed_attempts + pin_failed_attempts FROM employees WHERE username = $1", "acceso."+name).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

// line arma una línea del historial con el ID de la persona y, si el objeto es ella, su identificador público.
func (s shop) line(what, name, entity string) string {
	s.t.Helper()
	person := s.web(name)
	if entity == "" {
		entity = "employee=" + person.EmployeePublicID.String()
	}
	return strings.Replace(what, "...", strings.TrimSpace("por="+strconv.FormatInt(person.EmployeeID, 10)+" "+entity), 1)
}

func TestBranchChanges(t *testing.T) {
	s := newShop(t)
	rosa, ana := s.web("rosa"), s.web("ana")
	este, err := s.CreateBranch(s.ctx, rosa, " Acceso  Este ")
	if err != nil {
		t.Fatal(err)
	}
	name, off := " Acceso  Sur ", false
	sur, err := s.UpdateBranch(s.ctx, rosa, este.PublicID, branches.Change{Name: &name})
	if err != nil || sur.Name != "Acceso Sur" || sur.PublicID != este.PublicID {
		t.Errorf("renombrada = %+v, %v", sur, err)
	}
	if closed, err := s.UpdateBranch(s.ctx, rosa, este.PublicID, branches.Change{IsActive: &off}); err != nil || closed.IsActive || closed.Name != "Acceso Sur" {
		t.Errorf("desactivada = %+v, %v", closed, err)
	}
	// Los rechazos por permiso quedan anotados. Lo que no existe para la persona, no.
	if _, err := s.CreateBranch(s.ctx, ana, "Acceso Oeste"); !errors.Is(err, ErrForbidden) {
		t.Errorf("la cajera crea una sucursal: %v", err)
	}
	if _, err := s.UpdateBranch(s.ctx, ana, s.branch("Centro"), branches.Change{Name: &name}); !errors.Is(err, ErrForbidden) {
		t.Errorf("la cajera renombra la suya: %v", err)
	}
	if _, err := s.UpdateBranch(s.ctx, ana, s.branch("Norte"), branches.Change{Name: &name}); !errors.Is(err, ErrOutOfReach) {
		t.Errorf("la cajera renombra otra: %v", err)
	}
	if _, err := s.UpdateBranch(s.ctx, rosa, uuid.New(), branches.Change{Name: &name}); !errors.Is(err, branches.ErrNotFound) {
		t.Errorf("sucursal que no existe: %v", err)
	}
	if _, err := s.AllBranches(s.ctx, ana); !errors.Is(err, ErrForbidden) {
		t.Errorf("la cajera lista las sucursales: %v", err)
	}
	ref := "branch=" + este.PublicID.String()
	s.wantHistory(
		s.line(`branch.create succeeded ... en=Acceso Sur {"name": "Acceso Este"}`, "rosa", ref),
		s.line(`branch.update succeeded ... en=Acceso Sur {"name": "Acceso Sur"}`, "rosa", ref),
		s.line(`branch.update succeeded ... en=Acceso Sur {"is_active": false}`, "rosa", ref),
		s.line("branch.create denied forbidden ...", "ana", " "),
		s.line("branch.update denied forbidden ... en=Acceso Centro", "ana", "branch="+s.branch("Centro").String()),
		s.line("branch.list denied forbidden ...", "ana", " "),
	)

	list, err := s.AllBranches(s.ctx, rosa)
	seen := map[string]bool{}
	for _, b := range list {
		seen[b.Name] = b.IsActive
	}
	if active, listed := seen["Acceso Sur"]; err != nil || !seen["Acceso Centro"] || !listed || active {
		t.Errorf("AllBranches = %v, %v; se esperaban también las desactivadas", seen, err)
	}
	if _, listed := seen["Acceso Oeste"]; listed {
		t.Error("quedó creada la sucursal rechazada")
	}
}

// El recorrido de un equipo: Luis lo estrena, Rosa lo autoriza en Norte y Nora lo bloquea.
func TestDeviceJourney(t *testing.T) {
	s := newShop(t)
	credential, err := s.EnrollDevice(s.ctx, "acceso.luis", anaPassword, " Celular  de Luis ", branches.Android)
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	var code, name string
	if err := s.tx.QueryRow(t.Context(), "SELECT public_id, code, name FROM devices WHERE credential_hash = $1", token.Hash(credential)).Scan(&id, &code, &name); err != nil {
		t.Fatal(err)
	}
	if got := s.where(id); got != "pending Centro" || name != "Celular de Luis" {
		t.Errorf("equipo nuevo: %s, %q", got, name)
	}
	if _, err := s.SignInPOS(s.ctx, credential, "acceso.luis", anaPassword); !errors.Is(err, branches.ErrDevicePending) {
		t.Errorf("ingreso en un equipo en espera: %v", err)
	}
	if err := s.AuthorizeDevice(s.ctx, s.web("rosa"), id, s.branch("Norte")); err != nil {
		t.Fatal(err)
	}
	luis, session := s.signInPOS(credential, "luis")
	device, err := s.SessionDevice(s.ctx, session)
	if err != nil || device.PublicID != id || device.BranchPublicID != s.branch("Norte") || device.LastSeenAt == nil {
		t.Errorf("equipo de la sesión = %+v, %v", device, err)
	}
	nora, _ := s.signInPOS(credential, "nora")
	if err := s.RevokeDevice(s.ctx, s.web("nora"), id); err != nil {
		t.Fatal(err)
	}
	if got := s.where(id); got != "revoked Norte" || s.isOpen(luis) || s.isOpen(nora) {
		t.Errorf("equipo %s, sesiones abiertas: %v y %v", got, s.isOpen(luis), s.isOpen(nora))
	}
	var open int
	if err := s.tx.QueryRow(t.Context(), "SELECT count(*) FROM sessions WHERE device_id = (SELECT id FROM devices WHERE public_id = $1) AND revoked_at IS NULL", id).Scan(&open); err != nil || open != 0 {
		t.Errorf("%d sesiones sin cerrar, %v", open, err)
	}
	if _, err := s.SignInPOS(s.ctx, credential, "acceso.luis", anaPassword); !errors.Is(err, branches.ErrDeviceRevoked) {
		t.Errorf("ingreso en un equipo bloqueado: %v", err)
	}
	if err := s.AuthorizeDevice(s.ctx, s.web("rosa"), id, s.branch("Norte")); !errors.Is(err, branches.ErrDeviceStatus) {
		t.Errorf("volver a autorizarlo: %v", err)
	}
	// Si aparece, se registra como nuevo.
	again, err := s.EnrollDevice(s.ctx, "acceso.luis", anaPassword, "Celular de Luis", branches.Android)
	if err != nil {
		t.Fatal(err)
	}
	var newID uuid.UUID
	if err := s.tx.QueryRow(t.Context(), "SELECT public_id FROM devices WHERE credential_hash = $1", token.Hash(again)).Scan(&newID); err != nil {
		t.Fatal(err)
	}
	if newID == id || s.where(newID) != "pending Centro" || s.where(id) != "revoked Norte" {
		t.Errorf("registrado como nuevo: %s; el bloqueado: %s", s.where(newID), s.where(id))
	}

	ref, on := "device="+id.String(), " equipo="+code+" en=Acceso Norte"
	s.wantHistory(
		s.line("device.create succeeded ... en=Acceso Centro", "luis", ref),
		s.line("device.authorize succeeded ... en=Acceso Norte", "rosa", ref),
		s.line("session.create succeeded ..."+on, "luis", "session="+luis.PublicID.String()),
		s.line("session.create succeeded ..."+on, "nora", "session="+nora.PublicID.String()),
		s.line("device.revoke succeeded ... en=Acceso Norte", "nora", ref),
		s.line("device.create succeeded ... en=Acceso Centro", "luis", "device="+newID.String()),
	)
}

func TestEnrollDeviceRejections(t *testing.T) {
	s := newShop(t)
	enroll := func(name, password, device string) error {
		_, err := s.EnrollDevice(s.ctx, "acceso."+name, password, device, branches.Android)
		return err
	}
	s.exec("UPDATE employees SET temporary_password_expires_at = now() + interval '1 hour' WHERE username = 'acceso.nora'")
	// Ni un nombre que no sirve, ni una clave temporal, ni una persona sin sucursal gastan intentos.
	for range 6 {
		if err := enroll("nora", anaPassword, "Celular"); !errors.Is(err, identity.ErrTemporaryPassword) {
			t.Fatalf("con una clave temporal: %v", err)
		}
		if err := enroll("luis", anaPassword, " "); !errors.Is(err, branches.ErrInvalidName) {
			t.Fatalf("sin nombre: %v", err)
		}
		if err := enroll("sofia", anaPassword, "Celular"); !errors.Is(err, ErrForbidden) {
			t.Fatalf("persona sin sucursal: %v", err)
		}
	}
	for _, person := range []string{"luis", "nora", "sofia"} {
		if n := s.failures(person); n != 0 {
			t.Errorf("%s gastó %d intentos", person, n)
		}
	}
	if err := enroll("luis", "otra-clave", "Celular"); !errors.Is(err, ErrInvalidCredentials) || s.failures("luis") != 1 {
		t.Errorf("clave incorrecta: %v, %d fallos", err, s.failures("luis"))
	}
	if err := enroll("nadie", anaPassword, "Celular"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("persona que no existe: %v", err)
	}
	want := slices.Repeat([]string{s.line("device.create denied forbidden ...", "sofia", "")}, 6)
	s.wantHistory(append(want, s.line("device.create denied wrong_password ...", "luis", ""))...)
	var devices int
	if err := s.tx.QueryRow(t.Context(), "SELECT count(*) FROM devices d JOIN branches b ON b.id = d.branch_id WHERE b.name LIKE 'Acceso %'").Scan(&devices); err != nil || devices != 0 {
		t.Errorf("quedaron %d equipos, %v", devices, err)
	}
	// La dueña no tiene puesto: puede estrenar uno en cualquier sucursal activa.
	if err := enroll("rosa", anaPassword, "PC"); err != nil {
		t.Errorf("la dueña estrena un equipo: %v", err)
	}
}

func TestSignInPOSWho(t *testing.T) {
	s := newShop(t)
	s.device("ZZA1", "Centro", "windows", "active")
	s.device("ZZA2", "Cerrada", "windows", "active")
	s.device("ZZA3", "Centro", "windows", "pending")
	s.device("ZZA4", "Centro", "windows", "revoked")
	want := []string{}
	for _, tt := range []struct {
		device, person, password string
		err                      error
		reason                   string // lo que se anota
	}{
		{"ZZA1", "rosa", anaPassword, nil, ""},
		{"ZZA1", "ana", anaPassword, nil, ""},
		{"ZZA1", "luis", anaPassword, nil, ""},
		{"ZZA1", "nora", anaPassword, ErrForbidden, "forbidden"},
		{"ZZA1", "sofia", anaPassword, ErrForbidden, "forbidden"},
		{"ZZA1", "ana", "otra-clave", ErrInvalidCredentials, "wrong_password"},
		{"ZZA1", "nadie", anaPassword, ErrInvalidCredentials, ""},
		// En una sucursal desactivada no ingresa nadie, ni siquiera la dueña.
		{"ZZA2", "nora", anaPassword, ErrForbidden, "forbidden"},
		{"ZZA2", "rosa", anaPassword, ErrForbidden, "forbidden"},
		// Un equipo sin autorizar no sirve para probar claves.
		{"ZZA3", "ana", "otra-clave", branches.ErrDevicePending, ""},
		{"ZZA4", "ana", "otra-clave", branches.ErrDeviceRevoked, ""},
		{"ZZA5", "ana", "otra-clave", branches.ErrDeviceRevoked, ""},
	} {
		before := 0
		if tt.person != "nadie" {
			before = s.failures(tt.person)
		}
		opened, err := s.SignInPOS(s.ctx, tt.device, "acceso."+tt.person, tt.password)
		if !errors.Is(err, tt.err) || s.isOpen(opened) != (tt.err == nil) {
			t.Errorf("%s en %s: %v, se esperaba %v", tt.person, tt.device, err, tt.err)
		}
		on := " equipo=" + tt.device + " en=Acceso " + map[string]string{"ZZA1": "Centro", "ZZA2": "Cerrada"}[tt.device]
		if tt.err == nil {
			want = append(want, s.line("session.create succeeded ..."+on, tt.person, "session="+opened.PublicID.String()))
		}
		if tt.reason != "" {
			want = append(want, s.line("session.create denied "+tt.reason+" ..."+on, tt.person, ""))
		}
		if tt.person == "nadie" {
			continue
		}
		wantFailures := before
		switch {
		case tt.reason == "wrong_password":
			wantFailures++
		case tt.err == nil || tt.reason == "forbidden":
			wantFailures = 0
		}
		if got := s.failures(tt.person); got != wantFailures {
			t.Errorf("%s en %s: %d fallos contados, se esperaban %d", tt.person, tt.device, got, wantFailures)
		}
	}
	s.wantHistory(want...)
}

// Una sesión del POS deja de servir en cuanto cambia algo de lo que la permitía.
func TestPOSSessionStops(t *testing.T) {
	stops := map[string]string{
		"equipo bloqueado":              "UPDATE devices SET status = 'revoked' WHERE code = 'ZZA1'",
		"equipo llevado a otro local":   "UPDATE devices SET branch_id = (SELECT id FROM branches WHERE name = 'Acceso Norte') WHERE code = 'ZZA1'",
		"sucursal desactivada":          "UPDATE branches SET is_active = false WHERE name = 'Acceso Centro'",
		"persona que ya no trabaja ahí": "DELETE FROM employee_branches WHERE employee_id = (SELECT id FROM employees WHERE username = 'acceso.ana')",
		"persona dada de baja":          "UPDATE employees SET is_active = false WHERE username = 'acceso.ana'",
		"sesión vencida":                "UPDATE sessions SET created_at = now() - interval '12 hours', expires_at = now() WHERE device_id IS NOT NULL",
	}
	check := func(name, person string) {
		t.Run(name+": "+person, func(t *testing.T) {
			s := newShop(t)
			s.device("ZZA1", "Centro", "windows", "active")
			opened, _ := s.signInPOS("ZZA1", person)
			s.exec(stops[name])
			if s.isOpen(opened) {
				t.Error("la sesión sigue sirviendo")
			}
		})
	}
	for name := range stops {
		check(name, "ana")
	}
	check("equipo bloqueado", "rosa")
	check("sucursal desactivada", "rosa")
	s := newShop(t)
	s.device("ZZA1", "Centro", "windows", "active")
	opened, session := s.signInPOS("ZZA1", "ana")
	if _, err := s.Session(s.ctx, opened.Token); !errors.Is(err, identity.ErrNoSession) {
		t.Errorf("el token del POS sirve en la web: %v", err)
	}
	if err := s.SignOut(s.ctx, session); err != nil || s.isOpen(opened) {
		t.Errorf("cerrar sesión en el POS: %v", err)
	}
	ref := "session=" + opened.PublicID.String()
	s.wantHistory(
		s.line("session.create succeeded ... equipo=ZZA1 en=Acceso Centro", "ana", ref),
		s.line("session.revoke succeeded ... equipo=ZZA1", "ana", ref),
	)
}

// Ana y Luis comparten la PC de Centro.
func TestSwitchPerson(t *testing.T) {
	s := newShop(t)
	s.device("ZZA1", "Centro", "windows", "active")
	s.device("ZZA2", "Centro", "android", "active")
	change := func(code, name, with string) (identity.OpenedSession, error) {
		return s.SwitchPerson(s.ctx, code, "acceso."+name, with)
	}
	ana, session := s.signInPOS("ZZA1", "ana")
	if _, err := change("ZZA1", "ana", pin); !errors.Is(err, identity.ErrPasswordRequired) {
		t.Errorf("sin PIN: %v", err)
	}
	if err := s.ChangePIN(s.ctx, session, anaPassword, pin); err != nil {
		t.Fatal(err)
	}
	luis, _ := s.signInPOS("ZZA1", "luis")
	back, err := change("ZZA1", "ana", pin)
	if err != nil {
		t.Fatal(err)
	}
	if s.isOpen(ana) || !s.isOpen(back) || !s.isOpen(luis) || !back.ExpiresAt.Equal(ana.ExpiresAt) {
		t.Errorf("al volver Ana: token anterior %v, nuevo %v, Luis %v; vence %v, antes %v", s.isOpen(ana), s.isOpen(back), s.isOpen(luis), back.ExpiresAt, ana.ExpiresAt)
	}
	if again, err := s.POSSession(s.ctx, back.Token); err != nil || again.Username != "acceso.ana" || again.ID != session.ID {
		t.Errorf("sesión retomada = %+v, %v", again, err)
	}
	if _, err := change("ZZA1", "ana", "1470"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("PIN incorrecto: %v", err)
	}
	for name, try := range map[string]func() error{
		"en otro equipo":        func() error { _, err := change("ZZA2", "ana", pin); return err },
		"persona que no existe": func() error { _, err := change("ZZA1", "nadie", pin); return err },
		"sin ingresar antes":    func() error { _, err := change("ZZA1", "nora", pin); return err },
	} {
		if err := try(); !errors.Is(err, identity.ErrPasswordRequired) {
			t.Errorf("%s: %v", name, err)
		}
	}
	on, ref := " equipo=ZZA1 en=Acceso Centro", "session="+ana.PublicID.String()
	s.wantHistory(
		s.line("session.create succeeded ..."+on, "ana", ref),
		s.line("pin.change succeeded ... equipo=ZZA1", "ana", ""),
		s.line("session.create succeeded ..."+on, "luis", "session="+luis.PublicID.String()),
		s.line("session.resume succeeded ..."+on, "ana", ref),
		s.line("session.resume denied wrong_pin ..."+on, "ana", ""),
	)
}

// Lo que obliga a volver a escribir la clave, o a otro equipo, aunque el PIN sea correcto.
func TestSwitchPersonStops(t *testing.T) {
	const newPassword = "otra-clave-larga"
	for _, tt := range []struct {
		name string
		do   func(shop, identity.Session) error
		want error
	}{
		{"cerró su sesión", func(s shop, own identity.Session) error { return s.SignOut(s.ctx, own) }, identity.ErrPasswordRequired},
		{"cambió su clave en la web", func(s shop, _ identity.Session) error {
			return s.ChangePassword(s.ctx, s.web("ana"), anaPassword, newPassword)
		}, identity.ErrPasswordRequired},
		{"le dieron una clave temporal", func(s shop, _ identity.Session) error {
			_, err := s.ResetPassword(s.ctx, "acceso.ana")
			return err
		}, identity.ErrPasswordRequired},
		{"pasaron 12 horas", func(s shop, _ identity.Session) error {
			s.exec("UPDATE sessions SET created_at = now() - interval '12 hours', expires_at = now() WHERE device_id IS NOT NULL")
			return nil
		}, identity.ErrPasswordRequired},
		{"bloquearon el equipo", func(s shop, _ identity.Session) error {
			var id uuid.UUID
			if err := s.tx.QueryRow(s.t.Context(), "SELECT public_id FROM devices WHERE code = 'ZZA1'").Scan(&id); err != nil {
				return err
			}
			return s.RevokeDevice(s.ctx, s.web("rosa"), id)
		}, branches.ErrDeviceRevoked},
		{"ya no trabaja en esa sucursal", func(s shop, own identity.Session) error {
			s.exec("DELETE FROM employee_branches WHERE employee_id = $1", own.EmployeeID)
			return nil
		}, ErrForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newShop(t)
			s.device("ZZA1", "Centro", "windows", "active")
			_, own := s.signInPOS("ZZA1", "ana")
			if err := s.ChangePIN(s.ctx, own, anaPassword, pin); err != nil {
				t.Fatal(err)
			}
			if err := tt.do(s, own); err != nil {
				t.Fatal(err)
			}
			before := len(s.history())
			// Seis veces: ninguna cuenta como un PIN equivocado.
			for range 6 {
				if opened, err := s.SwitchPerson(s.ctx, "ZZA1", "acceso.ana", pin); !errors.Is(err, tt.want) || s.isOpen(opened) {
					t.Fatalf("error = %v, se esperaba %v", err, tt.want)
				}
			}
			if n := s.failures("ana"); n != 0 {
				t.Errorf("%d fallos contados", n)
			}
			want := []string{}
			if tt.want == ErrForbidden {
				want = slices.Repeat([]string{s.line("session.resume denied forbidden ... equipo=ZZA1 en=Acceso Centro", "ana", "")}, 6)
			}
			if got := s.history()[before:]; !slices.Equal(got, want) {
				t.Errorf("auditoría = %q, se esperaba %q", got, want)
			}
		})
	}
}

// Cinco fallos bloquean el PIN y no la clave. El bloqueo responde lo mismo que un PIN incorrecto y no llena el historial.
func TestPINLockoutHistory(t *testing.T) {
	s := newShop(t)
	s.device("ZZA1", "Centro", "windows", "active")
	_, own := s.signInPOS("ZZA1", "ana")
	if err := s.ChangePIN(s.ctx, own, anaPassword, pin); err != nil {
		t.Fatal(err)
	}
	before := len(s.history())
	for range 8 {
		if _, err := s.SwitchPerson(s.ctx, "ZZA1", "acceso.ana", "1470"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatal(err)
		}
	}
	if _, err := s.SwitchPerson(s.ctx, "ZZA1", "acceso.ana", pin); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("con el PIN bloqueado, el correcto dio %v", err)
	}
	if n := len(s.history()) - before; n != 5 {
		t.Errorf("%d filas de auditoría, se esperaban 5", n)
	}
	s.signInPOS("ZZA1", "ana")
	if _, err := s.SignIn(s.ctx, "acceso.ana", anaPassword); err != nil {
		t.Errorf("el PIN bloqueado también bloquea la web: %v", err)
	}
}

func TestMoveOwnDevice(t *testing.T) {
	for _, tt := range []struct {
		name, person, platform, target string
		want                           error
	}{
		{"Luis lleva su celular a Norte", "luis", "android", "Norte", nil},
		{"Luis mueve la PC", "luis", "windows", "Norte", ErrForbidden},
		{"la dueña lleva un celular a Norte", "rosa", "android", "Norte", nil},
		// Desde la caja bastaría su PIN: la mueve en la web.
		{"la dueña mueve la PC", "rosa", "windows", "Norte", ErrForbidden},
		{"Ana no trabaja en Norte", "ana", "android", "Norte", ErrOutOfReach},
		{"a una sucursal desactivada", "rosa", "android", "Cerrada", ErrOutOfReach},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newShop(t)
			id := s.device("ZZA1", "Centro", tt.platform, "active")
			other := s.device("ZZA2", "Centro", "android", "active")
			ana, _ := s.signInPOS("ZZA1", "ana")
			opened, own := s.signInPOS("ZZA1", tt.person)
			before := len(s.history())
			if err := s.MoveOwnDevice(s.ctx, own, s.branch(tt.target)); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, se esperaba %v", err, tt.want)
			}
			where, history := "Centro", []string{}
			switch tt.want {
			case nil:
				where = tt.target
				history = append(history, s.line("device.move succeeded ... equipo=ZZA1 en=Acceso "+where, tt.person, "device="+id.String()))
			case ErrForbidden:
				history = append(history, s.line("device.move denied forbidden ... equipo=ZZA1 en=Acceso Centro", tt.person, "device="+id.String()))
			}
			if got := s.where(id); got != "active "+where || s.where(other) != "active Centro" {
				t.Errorf("quedó %s; el otro, %s", got, s.where(other))
			}
			if got := s.history()[before:]; !slices.Equal(got, history) {
				t.Errorf("auditoría = %q, se esperaba %q", got, history)
			}
			if !s.isOpen(opened) {
				t.Error("se cerró la sesión de quien lo lleva")
			}
			// Quien no trabaja en el nuevo local deja de poder usarlo.
			if tt.want == nil && s.isOpen(ana) {
				t.Error("Ana sigue con sesión en un equipo de Norte")
			}
		})
	}
	s := newShop(t)
	s.device("ZZA1", "Centro", "android", "active")
	_, own := s.signInPOS("ZZA1", "luis")
	if err := s.MoveOwnDevice(s.ctx, own, uuid.New()); !errors.Is(err, ErrOutOfReach) {
		t.Errorf("a una sucursal que no existe: %v", err)
	}
	// Entre que empezó la petición y retuvo el equipo, Rosa lo pudo llevar a un local donde Luis no trabaja.
	s.exec("DELETE FROM employee_branches WHERE employee_id = $1 AND branch_id = (SELECT id FROM branches WHERE name = 'Acceso Centro')", own.EmployeeID)
	if err := s.MoveOwnDevice(s.ctx, own, s.branch("Norte")); !errors.Is(err, ErrOutOfReach) {
		t.Errorf("desde una sucursal donde ya no trabaja: %v", err)
	}
}

func TestManageDevices(t *testing.T) {
	s := newShop(t)
	rosa := s.web("rosa")
	id := s.device("ZZA1", "Centro", "windows", "pending")
	for name, err := range map[string]error{
		"autorizar": s.AuthorizeDevice(s.ctx, s.web("ana"), id, s.branch("Centro")),
		"mover":     s.MoveDevice(s.ctx, s.web("ana"), id, s.branch("Centro")),
		"bloquear":  s.RevokeDevice(s.ctx, s.web("luis"), id),
	} {
		if !errors.Is(err, ErrForbidden) {
			t.Errorf("%s sin permiso: %v", name, err)
		}
	}
	if err := s.AuthorizeDevice(s.ctx, rosa, id, s.branch("Cerrada")); !errors.Is(err, ErrOutOfReach) {
		t.Errorf("autorizar en una sucursal desactivada: %v", err)
	}
	if err := s.MoveDevice(s.ctx, rosa, id, s.branch("Norte")); !errors.Is(err, branches.ErrDeviceStatus) {
		t.Errorf("mover uno en espera: %v", err)
	}
	if got := s.where(id); got != "pending Centro" {
		t.Errorf("tras los rechazos quedó %s", got)
	}
	if err := s.AuthorizeDevice(s.ctx, rosa, id, s.branch("Centro")); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveDevice(s.ctx, rosa, id, s.branch("Norte")); err != nil || s.where(id) != "active Norte" {
		t.Errorf("mover una PC: %v, quedó %s", err, s.where(id))
	}
	// Un equipo de una sucursal desactivada también se puede perder.
	lost := s.device("ZZA2", "Cerrada", "android", "active")
	if err := s.RevokeDevice(s.ctx, s.web("nora"), lost); !errors.Is(err, ErrOutOfReach) {
		t.Errorf("la cajera bloquea uno de una sucursal desactivada: %v", err)
	}
	if err := s.RevokeDevice(s.ctx, rosa, lost); err != nil {
		t.Errorf("la dueña bloquea uno de una sucursal desactivada: %v", err)
	}
	if err := s.RevokeDevice(s.ctx, rosa, lost); !errors.Is(err, branches.ErrDeviceStatus) {
		t.Errorf("bloquearlo dos veces: %v", err)
	}
	ref := "device=" + id.String()
	s.wantHistory(
		s.line("device.authorize denied forbidden ... en=Acceso Centro", "ana", ref),
		s.line("device.move denied forbidden ... en=Acceso Centro", "ana", ref),
		s.line("device.revoke denied forbidden ... en=Acceso Centro", "luis", ref),
		s.line("device.authorize succeeded ... en=Acceso Centro", "rosa", ref),
		s.line("device.move succeeded ... en=Acceso Norte", "rosa", ref),
		s.line("device.revoke succeeded ... en=Acceso Cerrada", "rosa", "device="+lost.String()),
	)
}

func TestDevicesBy(t *testing.T) {
	s := newShop(t)
	s.device("ZZA1", "Centro", "windows", "active")
	s.device("ZZA2", "Centro", "android", "pending")
	s.device("ZZA3", "Centro", "android", "revoked")
	s.device("ZZA4", "Norte", "windows", "active")
	s.device("ZZA5", "Cerrada", "windows", "active")
	in := map[string]string{"ZZA1": "Centro", "ZZA2": "Centro", "ZZA3": "Centro", "ZZA4": "Norte", "ZZA5": "Cerrada"}
	for person, want := range map[string][]string{
		"rosa": {"ZZA1", "ZZA2", "ZZA3", "ZZA4", "ZZA5"},
		"ana":  {"ZZA1", "ZZA2", "ZZA3"},
		"nora": {"ZZA4"},
		// En Norte es empleada: ahí no puede bloquear.
		"marta": {"ZZA1", "ZZA2", "ZZA3"},
		"luis":  nil, "sofia": nil,
	} {
		list, err := s.Devices(s.ctx, s.web(person))
		if (want == nil) != errors.Is(err, ErrForbidden) || want != nil && err != nil {
			t.Errorf("%s: %v", person, err)
		}
		var got []string
		for _, d := range list {
			// La base de desarrollo puede tener otros equipos, y la dueña los ve.
			if strings.HasPrefix(d.Code, "ZZA") || person != "rosa" {
				got = append(got, d.Code)
			}
			if branch, ok := in[d.Code]; ok && d.BranchPublicID != s.branch(branch) {
				t.Errorf("%s ve %s en la sucursal %s, está en %s", person, d.Code, d.BranchPublicID, branch)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s ve %v, se esperaba %v", person, got, want)
		}
	}
	denied := s.history()
	slices.Sort(denied)
	expected := []string{s.line("device.list denied forbidden ...", "luis", " "), s.line("device.list denied forbidden ...", "sofia", " ")}
	slices.Sort(expected)
	if !slices.Equal(denied, expected) {
		t.Errorf("auditoría = %q, se esperaba %q", denied, expected)
	}
}

// El permiso vale en la sucursal del puesto que lo da, no en las demás de la persona.
func TestPermissionStaysInItsBranch(t *testing.T) {
	s := newShop(t)
	centro, norte := s.device("ZZA1", "Centro", "windows", "active"), s.device("ZZA2", "Norte", "windows", "active")
	if err := s.RevokeDevice(s.ctx, s.web("marta"), norte); !errors.Is(err, ErrForbidden) || s.where(norte) != "active Norte" {
		t.Errorf("bloquear donde es empleada: %v, quedó %s", err, s.where(norte))
	}
	if err := s.RevokeDevice(s.ctx, s.web("marta"), centro); err != nil || s.where(centro) != "revoked Centro" {
		t.Errorf("bloquear donde es cajera: %v, quedó %s", err, s.where(centro))
	}
}

// La dueña cambia los permisos de un puesto y vale desde la siguiente petición.
func TestPermissionsFollowTheRole(t *testing.T) {
	s := newShop(t)
	id := s.device("ZZA1", "Centro", "android", "active")
	if err := s.RevokeDevice(s.ctx, s.web("luis"), id); !errors.Is(err, ErrForbidden) {
		t.Errorf("el empleado bloquea sin permiso: %v", err)
	}
	s.exec("INSERT INTO role_permissions (role_id, permission_code) SELECT id, 'device.revoke' FROM roles WHERE code = 'seller'")
	s.exec("DELETE FROM role_permissions WHERE permission_code = 'device.revoke' AND role_id = (SELECT id FROM roles WHERE code = 'cashier')")
	if err := s.RevokeDevice(s.ctx, s.web("ana"), id); !errors.Is(err, ErrForbidden) {
		t.Errorf("la cajera bloquea sin permiso: %v", err)
	}
	if err := s.RevokeDevice(s.ctx, s.web("luis"), id); err != nil {
		t.Errorf("el empleado bloquea con permiso: %v", err)
	}
}

package access

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

func ptr[T any](v T) *T { return &v }

// role es el identificador público de un puesto inicial.
func (s shop) role(code string) (id uuid.UUID) {
	s.t.Helper()
	if err := s.tx.QueryRow(s.t.Context(), "SELECT public_id FROM roles WHERE code = $1", code).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// newRole agrega un puesto que nadie tiene.
func (s shop) newRole(name string) (id uuid.UUID) {
	s.t.Helper()
	if err := s.tx.QueryRow(s.t.Context(), "INSERT INTO roles (name) VALUES ($1) RETURNING public_id", name).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// pedro es otro dueño.
func (s shop) pedro() identity.Session {
	s.t.Helper()
	s.exec("INSERT INTO employees (full_name, username, password_hash, is_owner) VALUES ('Pedro', 'acceso.pedro', $1, true)", dbtest.SecretHash(anaPassword))
	return s.web("pedro")
}

// employee es una persona como la ve la dueña.
func (s shop) employee(name string) Employee {
	s.t.Helper()
	list, err := s.Employees(s.ctx, s.web("rosa"))
	if err != nil {
		s.t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(e Employee) bool { return e.Username == "acceso."+name })
	if i < 0 {
		s.t.Fatalf("falta %s en la lista", name)
	}
	return list[i]
}

func (s shop) wantJobs(name string, want ...Job) {
	s.t.Helper()
	if got := s.employee(name).Jobs; !slices.Equal(got, want) {
		s.t.Errorf("puestos de %s = %v, se esperaba %v", name, got, want)
	}
}

// snapshot es todo lo que estas acciones pueden cambiar.
func (s shop) snapshot() (state string) {
	s.t.Helper()
	if err := s.tx.QueryRow(s.t.Context(), `
		SELECT concat_ws(' | ',
			(SELECT string_agg(e::text, ' ' ORDER BY id) FROM employees e),
			(SELECT string_agg(eb::text, ' ' ORDER BY employee_id, branch_id) FROM employee_branches eb),
			(SELECT string_agg(r::text, ' ' ORDER BY id) FROM roles r),
			(SELECT string_agg(rp::text, ' ' ORDER BY role_id, permission_code) FROM role_permissions rp),
			(SELECT string_agg(s::text, ' ' ORDER BY id) FROM sessions s))`).Scan(&state); err != nil {
		s.t.Fatal(err)
	}
	return state
}

// El recorrido de una persona: Rosa registra a Eva, le da un puesto, se lo cambia, se lo quita, la da de baja y la reactiva.
func TestEmployeeJourney(t *testing.T) {
	s := newShop(t)
	rosa := s.web("rosa")
	centro, norte := s.branch("Centro"), s.branch("Norte")
	cashier, seller := s.role("cashier"), s.role("seller")

	eva, first, err := s.CreateEmployee(s.ctx, rosa, identity.Profile{FullName: " Eva  Paz ", Username: " Acceso.EVA ", Email: " eva@tienda.example "})
	if err != nil {
		t.Fatal(err)
	}
	want := Employee{Employee: identity.Employee{
		Person:   identity.Person{EmployeeID: s.web("eva").EmployeeID, EmployeePublicID: eva},
		Profile:  identity.Profile{FullName: "Eva Paz", Username: "acceso.eva", Email: "eva@tienda.example"},
		IsActive: true,
	}, Jobs: []Job{}}
	if got := s.employee("eva"); !reflect.DeepEqual(got, want) {
		t.Errorf("registrada = %+v, se esperaba %+v", got, want)
	}
	// temporary comprueba que una clave es la temporal de Eva, vence en 24 horas y la obliga a poner la suya.
	temporary := func(password string) identity.OpenedSession {
		t.Helper()
		var hours float64
		if err := s.tx.QueryRow(t.Context(), "SELECT coalesce(extract(epoch FROM temporary_password_expires_at - now()) / 3600, 0)::float8 FROM employees WHERE public_id = $1", eva).Scan(&hours); err != nil || hours != 24 {
			t.Errorf("la clave vence en %v horas, %v", hours, err)
		}
		opened, err := s.SignIn(s.ctx, "acceso.eva", password)
		if err != nil {
			t.Fatalf("ingresar con la clave temporal: %v", err)
		}
		session, err := s.Session(s.ctx, opened.Token)
		if err != nil || !session.MustChangePassword || session.IsOwner || session.EmployeePublicID != eva {
			t.Errorf("sesión con la clave temporal = %+v, %v", session, err)
		}
		return opened
	}
	one := temporary(first)

	for _, job := range []Job{{norte, seller}, {norte, cashier}, {centro, seller}} {
		if err := s.AssignEmployee(s.ctx, rosa, eva, job.BranchPublicID, job.RolePublicID); err != nil {
			t.Fatal(err)
		}
	}
	s.wantJobs("eva", Job{centro, seller}, Job{norte, cashier})
	if err := s.UnassignEmployee(s.ctx, rosa, eva, centro); err != nil {
		t.Fatal(err)
	}
	s.wantJobs("eva", Job{norte, cashier})
	// Lo de los demás no cambia.
	s.wantJobs("luis", Job{centro, seller}, Job{norte, seller})

	if err := s.DeactivateEmployee(s.ctx, rosa, eva); err != nil {
		t.Fatal(err)
	}
	if got := s.employee("eva"); got.IsActive || !slices.Equal(got.Jobs, []Job{{norte, cashier}}) {
		t.Errorf("de baja = %+v; conserva sus puestos", got)
	}
	if _, err := s.Session(s.ctx, one.Token); !errors.Is(err, identity.ErrNoSession) {
		t.Errorf("su sesión tras la baja: %v", err)
	}
	if _, err := s.SignIn(s.ctx, "acceso.eva", first); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("ingresar de baja: %v", err)
	}

	second, err := s.ReactivateEmployee(s.ctx, rosa, eva)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.employee("eva"); !got.IsActive || !slices.Equal(got.Jobs, []Job{{norte, cashier}}) {
		t.Errorf("reactivada = %+v", got)
	}
	if _, err := s.Session(s.ctx, one.Token); !errors.Is(err, identity.ErrNoSession) {
		t.Errorf("la sesión de antes de la baja volvió a servir: %v", err)
	}
	if _, err := s.SignIn(s.ctx, "acceso.eva", first); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("la clave de antes de la baja: %v", err)
	}
	two := temporary(second)
	third, err := s.ResetEmployeePassword(s.ctx, rosa, eva)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(s.ctx, two.Token); !errors.Is(err, identity.ErrNoSession) {
		t.Errorf("la sesión tras otra clave temporal: %v", err)
	}
	three := temporary(third)

	ref := "employee=" + eva.String()
	jobIn := func(branch string, role uuid.UUID) string {
		return s.line(`employee.assign succeeded ... en=Acceso `+branch+` {"role_id": "`+role.String()+`"}`, "rosa", ref)
	}
	signedIn := func(o identity.OpenedSession) string {
		return s.line("session.create succeeded ...", "eva", "session="+o.PublicID.String())
	}
	s.wantHistory(
		s.line(`employee.create succeeded ... {"email": "eva@tienda.example", "username": "acceso.eva", "full_name": "Eva Paz"}`, "rosa", ref),
		signedIn(one),
		jobIn("Norte", seller), jobIn("Norte", cashier), jobIn("Centro", seller),
		s.line("employee.unassign succeeded ... en=Acceso Centro", "rosa", ref),
		s.line("employee.deactivate succeeded ...", "rosa", ref),
		s.line("employee.reactivate succeeded ...", "rosa", ref),
		s.line("session.create denied wrong_password ...", "eva", ""),
		signedIn(two),
		s.line("password.reset succeeded ...", "rosa", ref),
		signedIn(three),
	)
}

// Lo que no se puede hacer no cambia nada y no se anota como hecho.
func TestEmployeeRejections(t *testing.T) {
	s := newShop(t)
	rosa, pedro := s.web("rosa"), s.pedro()
	s.exec("UPDATE employees SET is_active = false WHERE username = 'acceso.nora'")
	s.exec("UPDATE employees SET email = 'Luis@tienda.example' WHERE username = 'acceso.luis'")
	s.device("ZZA1", "Centro", "windows", "active")
	_, onPC := s.signInPOS("ZZA1", "luis")
	inactive := s.newRole("Acceso Inactivo")
	s.exec("UPDATE roles SET is_active = false WHERE public_id = $1", inactive)
	ref := func(name string) uuid.UUID { return s.web(name).EmployeePublicID }
	ana, luis, nora, nobody := ref("ana"), ref("luis"), ref("nora"), uuid.New()
	centro, cashier := s.branch("Centro"), s.role("cashier")
	create := func(p identity.Profile) func() error {
		return func() error { _, _, err := s.CreateEmployee(s.ctx, rosa, p); return err }
	}
	update := func(c identity.ProfileChange) func() error {
		return func() error { return s.UpdateEmployee(s.ctx, rosa, ana, c) }
	}
	assign := func(id, branch, role uuid.UUID) func() error {
		return func() error { return s.AssignEmployee(s.ctx, rosa, id, branch, role) }
	}
	reactivate := func(id uuid.UUID) func() error {
		return func() error { _, err := s.ReactivateEmployee(s.ctx, rosa, id); return err }
	}
	reset := func(id uuid.UUID) func() error {
		return func() error { _, err := s.ResetEmployeePassword(s.ctx, rosa, id); return err }
	}
	before, history := s.snapshot(), len(s.history())
	for _, tt := range []struct {
		name string
		do   func() error
		want error
	}{
		{"registrar sin nombre", create(identity.Profile{FullName: " ", Username: "acceso.eva"}), identity.ErrInvalidName},
		{"registrar con un usuario que no sirve", create(identity.Profile{FullName: "Eva", Username: "eva paz"}), identity.ErrInvalidUsername},
		{"registrar con un correo que no sirve", create(identity.Profile{FullName: "Eva", Username: "acceso.eva", Email: "eva"}), identity.ErrInvalidEmail},
		{"registrar un usuario repetido", create(identity.Profile{FullName: "Eva", Username: "ACCESO.luis"}), identity.ErrUsernameTaken},
		// También el de quien está de baja: volverá con él.
		{"registrar el usuario de quien está de baja", create(identity.Profile{FullName: "Eva", Username: "acceso.nora"}), identity.ErrUsernameTaken},
		{"registrar un correo repetido", create(identity.Profile{FullName: "Eva", Username: "acceso.eva", Email: "LUIS@tienda.example"}), identity.ErrEmailTaken},
		{"corregir sin nombre", update(identity.ProfileChange{FullName: ptr("")}), identity.ErrInvalidName},
		{"corregir con un usuario que no sirve", update(identity.ProfileChange{Username: ptr("x")}), identity.ErrInvalidUsername},
		{"corregir con un correo que no sirve", update(identity.ProfileChange{Email: ptr("ana@")}), identity.ErrInvalidEmail},
		{"corregir con el usuario de otra persona", update(identity.ProfileChange{Username: ptr("acceso.luis")}), identity.ErrUsernameTaken},
		{"corregir con el correo de otra persona", update(identity.ProfileChange{Email: ptr("luis@TIENDA.example")}), identity.ErrEmailTaken},
		{"corregir a nadie", func() error { return s.UpdateEmployee(s.ctx, rosa, nobody, identity.ProfileChange{}) }, identity.ErrNotFound},
		{"darse de baja", func() error { return s.DeactivateEmployee(s.ctx, rosa, rosa.EmployeePublicID) }, ErrOwnAccount},
		{"darse de baja otro dueño", func() error { return s.DeactivateEmployee(s.ctx, pedro, pedro.EmployeePublicID) }, ErrOwnAccount},
		{"dar de baja dos veces", func() error { return s.DeactivateEmployee(s.ctx, rosa, nora) }, identity.ErrEmployeeStatus},
		{"dar de baja a nadie", func() error { return s.DeactivateEmployee(s.ctx, rosa, nobody) }, identity.ErrNotFound},
		// Le cambiaría la clave a quien está trabajando.
		{"reactivar a quien está activo", reactivate(luis), identity.ErrEmployeeStatus},
		{"reactivarse", reactivate(rosa.EmployeePublicID), identity.ErrEmployeeStatus},
		{"reactivar a nadie", reactivate(nobody), identity.ErrNotFound},
		{"darse una clave temporal", reset(rosa.EmployeePublicID), ErrOwnAccount},
		{"dar una clave a quien está de baja", reset(nora), identity.ErrEmployeeStatus},
		{"dar una clave a nadie", reset(nobody), identity.ErrNotFound},
		{"dar un puesto a un dueño", assign(pedro.EmployeePublicID, centro, cashier), identity.ErrOwnerJob},
		{"dar un puesto a nadie", assign(nobody, centro, cashier), identity.ErrNotFound},
		{"dar un puesto en ninguna sucursal", assign(luis, nobody, cashier), branches.ErrNotFound},
		{"dar un puesto que no existe", assign(luis, centro, nobody), identity.ErrNotFound},
		{"dar un puesto desactivado", assign(luis, centro, inactive), identity.ErrRoleInactive},
		{"quitar un puesto que no tiene", func() error { return s.UnassignEmployee(s.ctx, rosa, ana, s.branch("Norte")) }, identity.ErrNotFound},
		{"quitar un puesto en ninguna sucursal", func() error { return s.UnassignEmployee(s.ctx, rosa, ana, nobody) }, branches.ErrNotFound},
		{"quitar un puesto a nadie", func() error { return s.UnassignEmployee(s.ctx, rosa, nobody, centro) }, identity.ErrNotFound},
		{"cerrar una sesión que no existe", func() error { return s.CloseEmployeeSession(s.ctx, rosa, luis, nobody) }, identity.ErrNotFound},
		{"cerrar la sesión de Luis como si fuera de Ana", func() error { return s.CloseEmployeeSession(s.ctx, rosa, ana, onPC.PublicID) }, identity.ErrNotFound},
		{"cerrar las sesiones de nadie", func() error { return s.CloseEmployeeSessions(s.ctx, rosa, nobody) }, identity.ErrNotFound},
		{"ver las sesiones de nadie", func() error { _, err := s.EmployeeSessions(s.ctx, rosa, nobody); return err }, identity.ErrNotFound},
	} {
		if err := tt.do(); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, se esperaba %v", tt.name, err, tt.want)
		}
		if after := s.snapshot(); after != before {
			t.Fatalf("%s dejó cambios:\n%s\nantes:\n%s", tt.name, after, before)
		}
	}
	if got := s.history()[history:]; len(got) != 0 {
		t.Errorf("auditoría = %q", got)
	}
}

// Nadie más administra personas ni puestos. Cada intento se rechaza antes de mirar si lo pedido existe, y se anota.
func TestOnlyOwnersManagePeople(t *testing.T) {
	s := newShop(t)
	centro, cashier := s.branch("Centro"), s.role("cashier")
	before := s.snapshot()
	for _, tt := range []struct {
		name         string
		target, role uuid.UUID
	}{
		{"ana", s.web("luis").EmployeePublicID, cashier},
		{"luis", s.web("luis").EmployeePublicID, cashier},
		{"sofia", s.web("luis").EmployeePublicID, cashier},
		{"ana", uuid.New(), uuid.New()},
	} {
		name, target := tt.name, tt.target
		person := s.web(name)
		employee, role := "employee="+target.String(), "role="+tt.role.String()
		var want []string
		start := len(s.history())
		for _, action := range []struct {
			name, entity string
			do           func() error
		}{
			{"employee.list", " ", func() error { _, err := s.Employees(s.ctx, person); return err }},
			{"employee.create", " ", func() error { _, _, err := s.CreateEmployee(s.ctx, person, identity.Profile{}); return err }},
			{"employee.update", employee, func() error {
				return s.UpdateEmployee(s.ctx, person, target, identity.ProfileChange{FullName: ptr("Otro")})
			}},
			{"employee.deactivate", employee, func() error { return s.DeactivateEmployee(s.ctx, person, target) }},
			{"employee.reactivate", employee, func() error { _, err := s.ReactivateEmployee(s.ctx, person, target); return err }},
			{"password.reset", employee, func() error { _, err := s.ResetEmployeePassword(s.ctx, person, target); return err }},
			{"employee.assign", employee, func() error { return s.AssignEmployee(s.ctx, person, target, centro, cashier) }},
			{"employee.unassign", employee, func() error { return s.UnassignEmployee(s.ctx, person, target, centro) }},
			{"session.list", employee, func() error { _, err := s.EmployeeSessions(s.ctx, person, target); return err }},
			{"session.revoke", employee, func() error { return s.CloseEmployeeSession(s.ctx, person, target, uuid.New()) }},
			{"session.revoke_all", employee, func() error { return s.CloseEmployeeSessions(s.ctx, person, target) }},
			{"role.list", " ", func() error { _, _, err := s.Roles(s.ctx, person); return err }},
			{"role.create", " ", func() error { _, err := s.CreateRole(s.ctx, person, "", nil); return err }},
			{"role.update", role, func() error {
				_, err := s.UpdateRole(s.ctx, person, tt.role, identity.RoleChange{Permissions: []string{}})
				return err
			}},
		} {
			if err := action.do(); !errors.Is(err, ErrForbidden) {
				t.Errorf("%s como %s: %v", action.name, name, err)
			}
			want = append(want, s.line(action.name+" denied forbidden ...", name, action.entity))
		}
		if got := s.history()[start:]; !slices.Equal(got, want) {
			t.Errorf("%s, auditoría:\n%s\nse esperaba:\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	if after := s.snapshot(); after != before {
		t.Errorf("quedaron cambios:\n%s\nantes:\n%s", after, before)
	}
}

// La lista sale por nombre, no por orden de registro.
func TestEmployeesByName(t *testing.T) {
	s := newShop(t)
	list, err := s.Employees(s.ctx, s.web("rosa"))
	var names []string
	for _, e := range list {
		if strings.HasPrefix(e.Username, "acceso.") {
			names = append(names, e.FullName)
		}
	}
	if want := []string{"Ana", "luis", "marta", "nora", "rosa", "sofia"}; err != nil || !slices.Equal(names, want) {
		t.Errorf("personas = %q, %v; se esperaba %q", names, err, want)
	}
}

func TestUpdateEmployee(t *testing.T) {
	s := newShop(t)
	rosa, luis := s.web("rosa"), s.web("luis").EmployeePublicID
	before := s.employee("luis")
	// Cada cambio deja igual lo que no menciona.
	for _, tt := range []struct {
		change  identity.ProfileChange
		want    identity.Profile
		changes string
	}{
		{identity.ProfileChange{Email: ptr(" luis@tienda.example ")}, identity.Profile{FullName: "luis", Username: "acceso.luis", Email: "luis@tienda.example"}, `{"email": "luis@tienda.example"}`},
		{identity.ProfileChange{FullName: ptr(" Luis  Mora ")}, identity.Profile{FullName: "Luis Mora", Username: "acceso.luis", Email: "luis@tienda.example"}, `{"full_name": "Luis Mora"}`},
		// Con otras mayúsculas, el correo sigue siendo el suyo.
		{identity.ProfileChange{Email: ptr("Luis@tienda.example")}, identity.Profile{FullName: "Luis Mora", Username: "acceso.luis", Email: "Luis@tienda.example"}, `{"email": "Luis@tienda.example"}`},
		{identity.ProfileChange{Email: ptr("")}, identity.Profile{FullName: "Luis Mora", Username: "acceso.luis"}, `{"email": ""}`},
		{identity.ProfileChange{Username: ptr(" Acceso.LMora ")}, identity.Profile{FullName: "Luis Mora", Username: "acceso.lmora"}, `{"username": "acceso.lmora"}`},
		{identity.ProfileChange{FullName: ptr("Luis"), Username: ptr("acceso.luis"), Email: ptr("l@tienda.example")}, identity.Profile{FullName: "Luis", Username: "acceso.luis", Email: "l@tienda.example"}, `{"email": "l@tienda.example", "username": "acceso.luis", "full_name": "Luis"}`},
	} {
		start := len(s.history())
		if err := s.UpdateEmployee(s.ctx, rosa, luis, tt.change); err != nil {
			t.Fatal(err)
		}
		want := before
		want.Profile = tt.want
		if got := s.employee(strings.TrimPrefix(tt.want.Username, "acceso.")); !reflect.DeepEqual(got, want) {
			t.Errorf("quedó %+v, se esperaba %+v", got, want)
		}
		if got, want := s.history()[start:], []string{s.line("employee.update succeeded ... "+tt.changes, "rosa", "employee="+luis.String())}; !slices.Equal(got, want) {
			t.Errorf("auditoría = %q, se esperaba %q", got, want)
		}
	}
	var noEmail bool
	if err := s.UpdateEmployee(s.ctx, rosa, luis, identity.ProfileChange{Email: ptr("")}); err != nil {
		t.Fatal(err)
	}
	// Nulo y no vacío: dos personas sin correo no chocan.
	if err := s.tx.QueryRow(t.Context(), "SELECT email IS NULL FROM employees WHERE public_id = $1", luis).Scan(&noEmail); err != nil || !noEmail {
		t.Errorf("sin correo: %v, %v", noEmail, err)
	}
	// Ingresa con el usuario nuevo y su clave de siempre, y la dueña también corrige lo suyo.
	if err := s.UpdateEmployee(s.ctx, rosa, rosa.EmployeePublicID, identity.ProfileChange{Username: ptr("acceso.jefa")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(s.ctx, "acceso.jefa", anaPassword); err != nil {
		t.Errorf("ingresar con el usuario corregido: %v", err)
	}
	if _, err := s.SignIn(s.ctx, "acceso.rosa", anaPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("ingresar con el usuario anterior: %v", err)
	}
}

// Rosa da de baja a otro dueño y lo reactiva. Sigue siendo dueño.
func TestDeactivateAnotherOwner(t *testing.T) {
	s := newShop(t)
	rosa, pedro := s.web("rosa"), s.pedro()
	if err := s.DeactivateEmployee(s.ctx, rosa, pedro.EmployeePublicID); err != nil {
		t.Fatal(err)
	}
	// Lo que Pedro había empezado antes de su baja ya no vale.
	for name, do := range map[string]func() error{
		"dar de baja a Rosa": func() error { return s.DeactivateEmployee(s.ctx, pedro, rosa.EmployeePublicID) },
		"cambiarle el correo": func() error {
			return s.UpdateEmployee(s.ctx, pedro, rosa.EmployeePublicID, identity.ProfileChange{Email: ptr("p@tienda.example")})
		},
		"reactivarse": func() error { _, err := s.ReactivateEmployee(s.ctx, pedro, pedro.EmployeePublicID); return err },
	} {
		if err := do(); !errors.Is(err, identity.ErrNoSession) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if rosa := s.employee("rosa"); !rosa.IsActive || rosa.Email != "" {
		t.Errorf("Rosa = %+v", rosa)
	}
	password, err := s.ReactivateEmployee(s.ctx, rosa, pedro.EmployeePublicID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(s.ctx, "acceso.pedro", password); err != nil || !s.employee("pedro").IsOwner {
		t.Errorf("Pedro reactivado: %v, %+v", err, s.employee("pedro"))
	}
}

// La baja, la clave temporal y el cierre de todas llegan a la web y al POS, y no tocan a los demás.
func TestSessionsEndWithTheirCause(t *testing.T) {
	for name, do := range map[string]func(shop, identity.Session, uuid.UUID) error{
		"darla de baja": func(s shop, rosa identity.Session, id uuid.UUID) error { return s.DeactivateEmployee(s.ctx, rosa, id) },
		"dar una temporal": func(s shop, rosa identity.Session, id uuid.UUID) error {
			_, err := s.ResetEmployeePassword(s.ctx, rosa, id)
			return err
		},
		"cerrarlas todas": func(s shop, rosa identity.Session, id uuid.UUID) error {
			return s.CloseEmployeeSessions(s.ctx, rosa, id)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			s.device("ZZA1", "Centro", "windows", "active")
			web, _ := s.signIn()
			onPOS, session := s.signInPOS("ZZA1", "ana")
			if err := s.ChangePIN(s.ctx, session, anaPassword, pin); err != nil {
				t.Fatal(err)
			}
			luis, _ := s.signInPOS("ZZA1", "luis")
			if err := do(s, s.web("rosa"), s.anaRef); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Session(s.ctx, web.Token); !errors.Is(err, identity.ErrNoSession) || s.isOpen(onPOS) {
				t.Errorf("web: %v; POS abierta: %v", err, s.isOpen(onPOS))
			}
			// Cerrada en la base, no solo oculta por la baja: reactivarla no la revive.
			var open int
			if err := s.tx.QueryRow(t.Context(), "SELECT count(*) FROM sessions WHERE employee_id = $1 AND revoked_at IS NULL", s.ana).Scan(&open); err != nil || open != 0 {
				t.Errorf("%d sesiones sin cerrar, %v", open, err)
			}
			if _, err := s.SwitchPerson(s.ctx, "ZZA1", anaUser, pin); !errors.Is(err, identity.ErrPasswordRequired) {
				t.Errorf("volver con el PIN: %v", err)
			}
			if !s.isOpen(luis) {
				t.Error("se cerró la sesión de Luis")
			}
		})
	}
}

func TestEmployeeSessions(t *testing.T) {
	s := newShop(t)
	rosa := s.web("rosa")
	s.device("ZZA0", "Norte", "android", "active")
	pc := s.device("ZZA1", "Centro", "windows", "active")
	s.device("ZZA2", "Norte", "android", "active")
	if list, err := s.EmployeeSessions(s.ctx, rosa, s.anaRef); err != nil || len(list) != 0 {
		t.Errorf("sin sesiones = %+v, %v", list, err)
	}
	expired, _ := s.signIn()
	s.exec("UPDATE sessions SET created_at = now() - interval '7 days', expires_at = now() WHERE public_id = $1", expired.PublicID)
	closed, session := s.signIn()
	if err := s.SignOut(s.ctx, session); err != nil {
		t.Fatal(err)
	}
	web, _ := s.signIn()
	onPOS, _ := s.signInPOS("ZZA1", "ana")
	s.signInPOS("ZZA1", "luis")

	var now time.Time
	if err := s.tx.QueryRow(t.Context(), "SELECT now()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	list, err := s.EmployeeSessions(s.ctx, rosa, s.anaRef)
	if err != nil || len(list) != 2 {
		t.Fatalf("sesiones = %+v, %v; se esperaban la del POS y la de la web", list, err)
	}
	if got := list[0]; got.PublicID != onPOS.PublicID || got.Device == nil || got.Device.PublicID != pc || got.Device.BranchPublicID != s.branch("Centro") ||
		!got.CreatedAt.Equal(now) || !got.ExpiresAt.Equal(now.Add(12*time.Hour)) {
		t.Errorf("la del POS = %+v", got)
	}
	if got := list[1]; got.PublicID != web.PublicID || got.Device != nil || !got.CreatedAt.Equal(now) || !got.ExpiresAt.Equal(onPOS.ExpiresAt.Add(6*24*time.Hour+12*time.Hour)) {
		t.Errorf("la de la web = %+v", got)
	}

	start := len(s.history())
	if err := s.CloseEmployeeSession(s.ctx, rosa, s.anaRef, web.PublicID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(s.ctx, web.Token); !errors.Is(err, identity.ErrNoSession) || !s.isOpen(onPOS) {
		t.Errorf("la cerrada: %v; la otra sigue abierta: %v", err, s.isOpen(onPOS))
	}
	for name, id := range map[string]uuid.UUID{"la misma": web.PublicID, "la vencida": expired.PublicID, "la que cerró Ana": closed.PublicID} {
		if err := s.CloseEmployeeSession(s.ctx, rosa, s.anaRef, id); !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("cerrar %s: %v", name, err)
		}
	}
	if err := s.CloseEmployeeSessions(s.ctx, rosa, s.anaRef); err != nil || s.isOpen(onPOS) {
		t.Errorf("cerrar todas: %v, la del POS abierta: %v", err, s.isOpen(onPOS))
	}
	if got, want := s.history()[start:], []string{
		s.line("session.revoke succeeded ...", "rosa", "session="+web.PublicID.String()),
		s.line("session.revoke_all succeeded ...", "rosa", "employee="+s.anaRef.String()),
	}; !slices.Equal(got, want) {
		t.Errorf("auditoría = %q, se esperaba %q", got, want)
	}
}

// La dueña cierra las demás suyas, por ejemplo la del celular que perdió, sin salir de donde está.
func TestCloseOwnSessions(t *testing.T) {
	s := newShop(t)
	open := func() (identity.OpenedSession, identity.Session) {
		t.Helper()
		opened, err := s.SignIn(s.ctx, "acceso.rosa", anaPassword)
		if err != nil {
			t.Fatal(err)
		}
		session, err := s.Session(s.ctx, opened.Token)
		if err != nil {
			t.Fatal(err)
		}
		return opened, session
	}
	lost, _ := open()
	used, rosa := open()
	if err := s.CloseEmployeeSessions(s.ctx, rosa, rosa.EmployeePublicID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(s.ctx, lost.Token); !errors.Is(err, identity.ErrNoSession) {
		t.Errorf("la del celular perdido: %v", err)
	}
	if _, err := s.Session(s.ctx, used.Token); err != nil {
		t.Errorf("la que está usando: %v", err)
	}
}

// Quitarle o cambiarle el puesto a alguien vale desde la siguiente petición, en la web y en el POS.
func TestJobChangesApplyAtOnce(t *testing.T) {
	s := newShop(t)
	rosa, luis := s.web("rosa"), s.web("luis")
	s.device("ZZA1", "Centro", "windows", "active")
	norte := s.device("ZZA2", "Norte", "android", "active")
	inCentro, _ := s.signInPOS("ZZA1", "luis")
	inNorte, _ := s.signInPOS("ZZA2", "luis")
	if err := s.UnassignEmployee(s.ctx, rosa, luis.EmployeePublicID, s.branch("Centro")); err != nil {
		t.Fatal(err)
	}
	if s.isOpen(inCentro) || !s.isOpen(inNorte) {
		t.Errorf("sin puesto en Centro, abierta: %v; en Norte, abierta: %v", s.isOpen(inCentro), s.isOpen(inNorte))
	}
	if err := s.RevokeDevice(s.ctx, luis, norte); !errors.Is(err, ErrForbidden) {
		t.Errorf("bloquear un equipo como empleado: %v", err)
	}
	if err := s.AssignEmployee(s.ctx, rosa, luis.EmployeePublicID, s.branch("Norte"), s.role("cashier")); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeDevice(s.ctx, luis, norte); err != nil {
		t.Errorf("bloquear un equipo como cajero: %v", err)
	}
	// Se prepara el personal antes de abrir un local.
	if err := s.AssignEmployee(s.ctx, rosa, luis.EmployeePublicID, s.branch("Cerrada"), s.role("seller")); err != nil {
		t.Errorf("dar un puesto en una sucursal desactivada: %v", err)
	}
	s.wantJobs("luis", Job{s.branch("Norte"), s.role("cashier")}, Job{s.branch("Cerrada"), s.role("seller")})
}

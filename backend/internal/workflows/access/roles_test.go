package access

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

// El recorrido de un puesto: Rosa crea Técnico, se lo da a Sofía, le cambia los permisos y el nombre, y lo desactiva.
func TestRoleJourney(t *testing.T) {
	s := newShop(t)
	rosa, sofia := s.web("rosa"), s.web("sofia")
	device := s.device("ZZA1", "Centro", "android", "active")
	others, _, err := s.Roles(s.ctx, rosa)
	if err != nil {
		t.Fatal(err)
	}
	role, err := s.CreateRole(s.ctx, rosa, " Acceso  Técnico ", nil)
	if err != nil || role.PublicID == uuid.Nil {
		t.Fatalf("CreateRole = %+v, %v", role, err)
	}
	id := role.PublicID
	// want comprueba lo que devolvió la acción y lo que ve la dueña en la lista, donde los demás puestos siguen igual.
	want := func(got identity.Role, err error, name string, active bool, permissions ...string) {
		t.Helper()
		expected := identity.Role{PublicID: id, Name: name, IsActive: active, Permissions: append([]string{}, permissions...)}
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Errorf("puesto = %+v, %v; se esperaba %+v", got, err, expected)
		}
		roles, _, err := s.Roles(s.ctx, rosa)
		if i := slices.IndexFunc(roles, func(r identity.Role) bool { return r.PublicID == id }); err != nil || i < 0 || !reflect.DeepEqual(roles[i], expected) {
			t.Errorf("lista = %+v, %v; se esperaba %+v", roles, err, expected)
		}
		rest := slices.DeleteFunc(roles, func(r identity.Role) bool { return r.PublicID == id })
		if !reflect.DeepEqual(rest, others) {
			t.Errorf("los demás puestos = %+v, estaban %+v", rest, others)
		}
	}
	update := func(c identity.RoleChange) (identity.Role, error) { return s.UpdateRole(s.ctx, rosa, id, c) }
	want(role, nil, "Acceso Técnico", true)

	if err := s.AssignEmployee(s.ctx, rosa, sofia.EmployeePublicID, s.branch("Centro"), id); err != nil {
		t.Fatal(err)
	}
	revoke := func() error { return s.RevokeDevice(s.ctx, sofia, device) }
	if err := revoke(); !errors.Is(err, ErrForbidden) {
		t.Errorf("sin permisos: %v", err)
	}
	// Repetido en la petición, se guarda una vez. Un cambio deja igual lo que no menciona.
	got, err := update(identity.RoleChange{Permissions: []string{revokeDevice, revokeDevice}})
	want(got, err, "Acceso Técnico", true, revokeDevice)
	got, err = update(identity.RoleChange{Name: ptr(" Acceso  Taller ")})
	want(got, err, "Acceso Taller", true, revokeDevice)
	got, err = update(identity.RoleChange{Permissions: []string{}})
	want(got, err, "Acceso Taller", true)
	if err := revoke(); !errors.Is(err, ErrForbidden) {
		t.Errorf("tras quitarle el permiso: %v", err)
	}
	got, err = update(identity.RoleChange{Permissions: []string{revokeDevice}})
	want(got, err, "Acceso Taller", true, revokeDevice)

	// Con alguien trabajando no se desactiva, ni se guarda lo demás que venía en la petición.
	if _, err := update(identity.RoleChange{Name: ptr("Acceso Otro"), IsActive: ptr(false), Permissions: []string{}}); !errors.Is(err, identity.ErrRoleInUse) {
		t.Errorf("desactivar el puesto de Sofía: %v", err)
	}
	got, err = update(identity.RoleChange{IsActive: ptr(true)})
	want(got, err, "Acceso Taller", true, revokeDevice)
	if err := revoke(); err != nil {
		t.Errorf("con el permiso: %v", err)
	}
	// Quien está de baja no cuenta. Si vuelve, su puesto desactivado no le da permisos.
	if err := s.DeactivateEmployee(s.ctx, rosa, sofia.EmployeePublicID); err != nil {
		t.Fatal(err)
	}
	got, err = update(identity.RoleChange{IsActive: ptr(false)})
	want(got, err, "Acceso Taller", false, revokeDevice)
	if _, err := s.ReactivateEmployee(s.ctx, rosa, sofia.EmployeePublicID); err != nil {
		t.Fatal(err)
	}
	if reachable, err := s.Branches(s.ctx, sofia.Person); err != nil || len(reachable) != 1 || len(reachable[0].Permissions) != 0 {
		t.Errorf("Sofía con un puesto desactivado = %+v, %v", reachable, err)
	}
	// Desactivarlo otra vez no choca con que Sofía lo tenga.
	got, err = update(identity.RoleChange{IsActive: ptr(false)})
	want(got, err, "Acceso Taller", false, revokeDevice)
	got, err = update(identity.RoleChange{IsActive: ptr(true)})
	want(got, err, "Acceso Taller", true, revokeDevice)

	created := []string{}
	for _, line := range s.history() {
		if strings.HasPrefix(line, "role.") {
			created = append(created, line)
		}
	}
	line := func(what string) string { return s.line(what, "rosa", "role="+id.String()) }
	if want := []string{
		line(`role.create succeeded ... {"name": "Acceso Técnico", "permissions": []}`),
		line(`role.update succeeded ... {"permissions": ["device.revoke"]}`),
		line(`role.update succeeded ... {"name": "Acceso Taller"}`),
		line(`role.update succeeded ... {"permissions": []}`),
		line(`role.update succeeded ... {"permissions": ["device.revoke"]}`),
		line(`role.update succeeded ... {"is_active": true}`),
		line(`role.update succeeded ... {"is_active": false}`),
		line(`role.update succeeded ... {"is_active": false}`),
		line(`role.update succeeded ... {"is_active": true}`),
	}; !slices.Equal(created, want) {
		t.Errorf("auditoría:\n%s\nse esperaba:\n%s", strings.Join(created, "\n"), strings.Join(want, "\n"))
	}
}

func TestRoleRejections(t *testing.T) {
	s := newShop(t)
	rosa := s.web("rosa")
	other := s.newRole("Acceso Técnico")
	cashier := s.role("cashier")
	create := func(name string, permissions ...string) func() error {
		return func() error { _, err := s.CreateRole(s.ctx, rosa, name, permissions); return err }
	}
	update := func(id uuid.UUID, c identity.RoleChange) func() error {
		return func() error { _, err := s.UpdateRole(s.ctx, rosa, id, c); return err }
	}
	before := s.snapshot()
	for _, tt := range []struct {
		name string
		do   func() error
		want error
	}{
		{"crear sin nombre", create(" "), identity.ErrInvalidRoleName},
		{"crear con 61 caracteres", create(strings.Repeat("ñ", 61)), identity.ErrInvalidRoleName},
		{"crear con un nombre repetido", create("ACCESO técnico"), identity.ErrRoleNameTaken},
		{"crear con un permiso inventado", create("Acceso Otro", revokeDevice, "device.explode"), identity.ErrUnknownPermission},
		// Lo que no se delega no está en la tabla, aunque el programa lo compruebe.
		{"crear con un permiso que no se da", create("Acceso Otro", createEmployee), identity.ErrUnknownPermission},
		{"crear con un permiso con un carácter nulo", create("Acceso Otro", "device\x00.revoke"), identity.ErrUnknownPermission},
		{"renombrar sin nombre", update(other, identity.RoleChange{Name: ptr("")}), identity.ErrInvalidRoleName},
		{"renombrar con el de otro", update(cashier, identity.RoleChange{Name: ptr("acceso TÉCNICO")}), identity.ErrRoleNameTaken},
		{"dar un permiso que no se da", update(cashier, identity.RoleChange{Permissions: []string{authorizeDevice}}), identity.ErrUnknownPermission},
		{"desactivar uno en uso", update(cashier, identity.RoleChange{IsActive: ptr(false)}), identity.ErrRoleInUse},
		{"cambiar uno que no existe", update(uuid.New(), identity.RoleChange{IsActive: ptr(true)}), identity.ErrNotFound},
	} {
		if err := tt.do(); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, se esperaba %v", tt.name, err, tt.want)
		}
		if after := s.snapshot(); after != before {
			t.Fatalf("%s dejó cambios:\n%s\nantes:\n%s", tt.name, after, before)
		}
	}
	s.wantHistory()
	if _, err := s.CreateRole(s.ctx, rosa, strings.Repeat("ñ", 60), nil); err != nil {
		t.Errorf("crear con 60 caracteres: %v", err)
	}
}

// La lista sale por nombre, no por orden de creación.
func TestRolesByName(t *testing.T) {
	s := newShop(t)
	last, first := s.newRole("Acceso Zapatero"), s.newRole("Acceso Bodeguero")
	roles, _, err := s.Roles(s.ctx, s.web("rosa"))
	at := func(id uuid.UUID) int {
		return slices.IndexFunc(roles, func(r identity.Role) bool { return r.PublicID == id })
	}
	if err != nil || at(first) < 0 || at(first) > at(last) {
		t.Errorf("puestos = %+v, %v", roles, err)
	}
}

// Solo se ofrecen los permisos de la tabla: lo que no se puede delegar no aparece.
func TestOfferedPermissions(t *testing.T) {
	s := newShop(t)
	_, offered, err := s.Roles(s.ctx, s.web("rosa"))
	if err != nil || !slices.Contains(offered, revokeDevice) {
		t.Errorf("permisos = %v, %v", offered, err)
	}
	for _, action := range []string{
		createBranch, updateBranch, listBranches, authorizeDevice, moveDevice,
		listEmployees, createEmployee, updateEmployee, deactivateEmployee, reactivateEmployee, assignEmployee, unassignEmployee,
		resetPassword, listSessions, revokeSession, revokeSessions, listRoles, createRole, updateRole,
	} {
		if slices.Contains(offered, action) {
			t.Errorf("se ofrece %s, que es solo de la dueña o el dueño", action)
		}
	}
}

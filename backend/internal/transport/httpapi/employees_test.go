package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

// object es un objeto JSON con las claves tal como viajan. Leído con los tipos del servidor, una clave cambiada o un dato
// interno de más pasarían sin aviso.
type object = map[string]any

// Al leer en un struct, Go no distingue mayúsculas: "Roles" en lugar de "roles" pasaría sin aviso.
var capitalizedKey = regexp.MustCompile(`"[A-Z]\w*":`)

// decode lee una respuesta y exige su estado, claves en minúsculas y que ningún intermediario la guarde.
func decode[T any](t *testing.T, res *httptest.ResponseRecorder, status int) (body T) {
	t.Helper()
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || res.Code != status {
		t.Fatalf("%d %s, %v; se esperaba %d", res.Code, res.Body, err, status)
	}
	if got := capitalizedKey.FindString(res.Body.String()); got != "" {
		t.Errorf("la clave %s viaja con mayúscula", got)
	}
	if got := res.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	return body
}

// Lo que la web recibe al registrar a alguien, darle un puesto, darlo de baja y reactivarlo.
func TestEmployeeOverHTTP(t *testing.T) {
	s := newShop(t)
	owner := s.signIn("dueña")
	type temporary struct {
		ID       string
		Password string `json:"temporary_password"`
	}
	signIn := func(password string) *httptest.ResponseRecorder {
		return s.call("POST", "/session", "", `{"username":"http.eva","password":"`+password+`"}`)
	}
	created := decode[temporary](t, s.call("POST", "/employees", owner, `{"full_name":" Eva  Paz ","username":"HTTP.Eva","email":"eva@tienda.example"}`), http.StatusCreated)
	eva := s.publicID("employees WHERE username = 'http.eva'")
	if created.ID != eva.String() {
		t.Errorf("id = %s, se esperaba %s", created.ID, eva)
	}
	res := signIn(created.Password)
	if res.Code != http.StatusNoContent {
		t.Fatalf("ingresar con la clave temporal: %d %s", res.Code, res.Body)
	}
	if got := s.answer(s.call("GET", "/branches", res.Result().Cookies()[0].Value, "")); got != "403 password_change_required" {
		t.Errorf("antes de poner su clave: %s", got)
	}

	path := "/employees/" + eva.String()
	// wantEmployee compara a una persona de la lista con todo lo que debe llevar, y con nada más.
	wantEmployee := func(username string, want object) {
		t.Helper()
		list := decode[struct{ Employees []object }](t, s.call("GET", "/employees", owner, ""), http.StatusOK).Employees
		i := slices.IndexFunc(list, func(e object) bool { return e["username"] == username })
		if i < 0 || !reflect.DeepEqual(list[i], want) {
			t.Errorf("%s = %v, se esperaba %v", username, list, want)
		}
	}
	// Una lista vacía, no nula: el cliente la recorre sin preguntar.
	wantEmployee("http.duena", object{
		"id": s.publicID("employees WHERE username = 'http.duena'").String(), "full_name": "dueña", "username": "http.duena",
		"is_owner": true, "is_active": true, "branches": []any{},
	})
	want := object{
		"id": eva.String(), "full_name": "Eva Paz", "username": "http.eva", "email": "eva@tienda.example",
		"is_owner": false, "is_active": true, "branches": []any{},
	}
	wantEmployee("http.eva", want)
	for _, tt := range []struct {
		method, path, body string
		change             func()
	}{
		{"PUT", path + "/branches/{Norte}", `{"role_id":"{puesto de cajero}"}`, func() {
			want["branches"] = []any{object{
				"branch_id": s.publicID("branches WHERE name = 'Http Norte'").String(), "role_id": s.publicID("roles WHERE code = 'cashier'").String(),
			}}
		}},
		{"PATCH", path, `{"full_name":" Eva  Mora "}`, func() { want["full_name"] = "Eva Mora" }},
		{"PATCH", path, `{"email":"mora@tienda.example"}`, func() { want["email"] = "mora@tienda.example" }},
		{"PATCH", path, `{"email":""}`, func() { delete(want, "email") }},
		{"POST", path + "/deactivation", "", func() { want["is_active"] = false }},
	} {
		if got := s.answer(s.call(tt.method, s.expand(tt.path), owner, s.expand(tt.body))); got != "204" {
			t.Errorf("%s %s: %s", tt.method, tt.path, got)
		}
		tt.change()
		wantEmployee("http.eva", want)
	}
	again := decode[temporary](t, s.call("POST", path+"/reactivation", owner, ""), http.StatusOK)
	if old, res := s.answer(signIn(created.Password)), signIn(again.Password); old != "401 invalid_credentials" || res.Code != http.StatusNoContent {
		t.Errorf("reactivada, con la clave de antes: %s; con la nueva: %d", old, res.Code)
	}
	reset := decode[temporary](t, s.call("POST", path+"/temporary-password", owner, ""), http.StatusOK)
	if old, res := s.answer(signIn(again.Password)), signIn(reset.Password); old != "401 invalid_credentials" || res.Code != http.StatusNoContent {
		t.Errorf("con otra temporal, la de antes: %s; la nueva: %d", old, res.Code)
	}
}

func TestEmployeeSessionsOverHTTP(t *testing.T) {
	s := newShop(t)
	owner := s.signIn("dueña")
	list := func() []object {
		t.Helper()
		return decode[struct{ Sessions []object }](t, s.call("GET", s.expand("/employees/{cajero}/sessions"), owner, ""), http.StatusOK).Sessions
	}
	if got := list(); got == nil || len(got) != 0 {
		t.Errorf("sin sesiones = %v", got)
	}
	web, onPOS := s.signIn("cajero"), s.signInPOS("cajero", "ZZH2")
	got := list()
	if len(got) != 2 {
		t.Fatalf("sesiones = %v", got)
	}
	id := func(where string) uuid.UUID {
		return s.publicID("sessions WHERE employee_id = (SELECT id FROM employees WHERE username = 'http.cajero') AND device_id " + where)
	}
	for i, want := range []struct {
		session object
		lasts   time.Duration
	}{
		{object{"id": id("IS NOT NULL").String(), "device": object{
			"id": s.publicID("devices WHERE code = 'ZZH2'").String(), "branch_id": s.publicID("branches WHERE name = 'Http Centro'").String(),
			"code": "ZZH2", "name": "Equipo ZZH2", "platform": "android", "status": "active", "last_seen_at": got[0]["created_at"],
		}}, 12 * time.Hour},
		{object{"id": id("IS NULL").String()}, 7 * 24 * time.Hour},
	} {
		created, createdErr := time.Parse(time.RFC3339, fmt.Sprint(got[i]["created_at"]))
		expires, expiresErr := time.Parse(time.RFC3339, fmt.Sprint(got[i]["expires_at"]))
		delete(got[i], "created_at")
		delete(got[i], "expires_at")
		if createdErr != nil || expiresErr != nil || expires.Sub(created) != want.lasts || !reflect.DeepEqual(got[i], want.session) {
			t.Errorf("sesión = %v del %v al %v, se esperaba %v", got[i], created, expires, want)
		}
	}
	isOpen := func() [2]bool {
		return [2]bool{s.call("GET", "/session", web, "").Code == http.StatusOK, s.callPOS("GET", "/session", onPOS, "").Code == http.StatusOK}
	}
	if res := s.call("DELETE", s.expand("/employees/{cajero}/sessions/")+id("IS NOT NULL").String(), owner, ""); res.Code != http.StatusNoContent || isOpen() != [2]bool{true, false} {
		t.Errorf("cerrar la del POS: %d, abiertas: %v", res.Code, isOpen())
	}
	if res := s.call("DELETE", s.expand("/employees/{cajero}/sessions"), owner, ""); res.Code != http.StatusNoContent || isOpen() != [2]bool{false, false} {
		t.Errorf("cerrar todas: %d, abiertas: %v", res.Code, isOpen())
	}
	// La propia que se está usando sigue abierta.
	other := s.signIn("dueña")
	if res := s.call("DELETE", s.expand("/employees/{dueña}/sessions"), owner, ""); res.Code != http.StatusNoContent ||
		s.call("GET", "/session", owner, "").Code != http.StatusOK || s.call("GET", "/session", other, "").Code != http.StatusUnauthorized {
		t.Errorf("cerrar las demás propias: %d", res.Code)
	}
}

func TestRolesOverHTTP(t *testing.T) {
	s := newShop(t)
	owner := s.signIn("dueña")
	// decodeRole quita el enlace al esquema que Huma agrega a cada respuesta.
	decodeRole := func(res *httptest.ResponseRecorder, status int) object {
		t.Helper()
		role := decode[object](t, res, status)
		delete(role, "$schema")
		return role
	}
	role := decodeRole(s.call("POST", "/roles", owner, `{"name":" Http  Técnico "}`), http.StatusCreated)
	id := s.publicID("roles WHERE name = 'Http Técnico'").String()
	want := object{"id": id, "name": "Http Técnico", "is_active": true, "permissions": []any{}}
	if !reflect.DeepEqual(role, want) {
		t.Errorf("creado = %v, se esperaba %v", role, want)
	}
	type roles struct {
		Roles       []object
		Permissions []string
	}
	list := func() roles {
		t.Helper()
		return decode[roles](t, s.call("GET", "/roles", owner, ""), http.StatusOK)
	}
	for _, tt := range []struct {
		body, key string
		value     any
	}{
		{`{"permissions":["device.revoke"]}`, "permissions", []any{"device.revoke"}},
		{`{}`, "name", "Http Técnico"},
		{`{"permissions":null}`, "permissions", []any{"device.revoke"}},
		{`{"name":"Http Taller"}`, "name", "Http Taller"},
		{`{"is_active":false}`, "is_active", false},
		{`{"permissions":[]}`, "permissions", []any{}},
		{`{"is_active":true}`, "is_active", true},
	} {
		want[tt.key] = tt.value
		if got := decodeRole(s.call("PATCH", "/roles/"+id, owner, tt.body), http.StatusOK); !reflect.DeepEqual(got, want) {
			t.Errorf("con %s = %v, se esperaba %v", tt.body, got, want)
		}
		if got := list().Roles; !slices.ContainsFunc(got, func(r object) bool { return reflect.DeepEqual(r, want) }) {
			t.Errorf("con %s, la lista = %v; falta %v", tt.body, got, want)
		}
	}
	created := decodeRole(s.call("POST", "/roles", owner, `{"name":"Http Bodega","permissions":["device.revoke"]}`), http.StatusCreated)
	if got := created["permissions"]; !reflect.DeepEqual(got, []any{"device.revoke"}) {
		t.Errorf("permisos al crear = %v", got)
	}
	if offered := list().Permissions; !slices.Contains(offered, "device.revoke") || slices.Contains(offered, "employee.create") {
		t.Errorf("permisos que se ofrecen = %q", offered)
	}
}

// Cada error de personas y puestos llega con su código, nunca como un fallo interno.
func TestEmployeeAndRoleErrors(t *testing.T) {
	s := newShop(t)
	owner := s.signIn("dueña")
	s.exec("UPDATE employees SET email = 'cajero@tienda.example' WHERE username = 'http.cajero'")
	s.exec("UPDATE employees SET is_active = false WHERE username = 'http.sin-sucursal'")
	for _, tt := range []struct{ method, path, body, want string }{
		{"POST", "/employees", `{"full_name":" ","username":"http.eva"}`, "422 invalid_name"},
		{"POST", "/employees", `{"full_name":"E\u0000va","username":"http.eva"}`, "422 invalid_name"},
		{"POST", "/employees", `{"full_name":"Eva","username":"eva paz"}`, "422 invalid_username"},
		{"POST", "/employees", `{"full_name":"Eva","username":"http.eva","email":"eva"}`, "422 invalid_email"},
		{"POST", "/employees", `{"full_name":"Eva","username":"http.eva","email":"e\u0000va@tienda.example"}`, "422 invalid_email"},
		{"POST", "/employees", `{"full_name":"Eva","username":"http.eva","email":"CAJERO@tienda.example"}`, "409 email_taken"},
		{"POST", "/employees", `{"full_name":"Eva"}`, "422 unprocessable_entity"},
		// Una dueña o un dueño se registra solo desde el servidor.
		{"POST", "/employees", `{"full_name":"Eva","username":"http.eva","is_owner":true}`, "422 unprocessable_entity"},
		{"PATCH", "/employees/{empleado}", `{"is_owner":true}`, "422 unprocessable_entity"},
		{"PATCH", "/employees/{empleado}", `{"username":"http.cajero"}`, "409 username_taken"},
		{"PATCH", "/employees/1", `{"full_name":"Eva"}`, "422 unprocessable_entity"},
		{"POST", "/employees/{sin sucursal}/deactivation", "", "409 employee_status_conflict"},
		{"POST", "/employees/{sin sucursal}/temporary-password", "", "409 employee_status_conflict"},
		{"POST", "/roles", `{"name":""}`, "422 invalid_name"},
		{"POST", "/roles", `{"name":"HTTP libre"}`, "409 role_name_taken"},
		{"POST", "/roles", `{"name":"Http Técnico","permissions":["employee.create"]}`, "422 unknown_permission"},
		{"POST", "/roles", `{"name":"Http Técnico","permissions":["device\u0000.revoke"]}`, "422 unknown_permission"},
		{"PATCH", "/roles/{puesto libre}", `{"permissions":["branch.create"]}`, "422 unknown_permission"},
		{"PATCH", "/roles/{puesto de cajero}", `{"name":"http LIBRE"}`, "409 role_name_taken"},
	} {
		s.attempt(func() {
			if got := s.answer(s.call(tt.method, s.expand(tt.path), owner, tt.body)); got != tt.want {
				t.Errorf("%s %s %s: %s, se esperaba %s", tt.method, tt.path, tt.body, got, tt.want)
			}
		})
	}
	s.exec("UPDATE roles SET is_active = false WHERE name = 'Http Libre'")
	if got := s.answer(s.call("PUT", s.expand("/employees/{empleado}/branches/{Centro}"), owner, s.expand(`{"role_id":"{puesto libre}"}`))); got != "409 role_inactive" {
		t.Errorf("dar un puesto desactivado: %s", got)
	}
}

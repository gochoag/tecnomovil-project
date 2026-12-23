package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/token"
)

const pin = "2580"

// newShop agrega a la tienda dos equipos activos y uno en espera en Centro, y dos en Norte. La credencial de cada uno es su
// código. También un producto con su presentación.
func newShop(t *testing.T) server {
	t.Helper()
	s := newServer(t)
	for _, d := range []struct{ code, branch, platform, status string }{
		{"ZZH1", "Http Centro", "windows", "active"},
		{"ZZH2", "Http Centro", "android", "active"},
		{"ZZH3", "Http Centro", "android", "pending"},
		{"ZZH4", "Http Norte", "android", "active"},
		{"ZZH5", "Http Norte", "android", "pending"},
	} {
		s.exec("INSERT INTO devices (branch_id, code, name, platform, status, credential_hash) SELECT id, $2, 'Equipo ' || $2, $3, $4, $5 FROM branches WHERE name = $1",
			d.branch, d.code, d.platform, d.status, token.Hash(d.code))
	}
	s.exec("INSERT INTO roles (name) VALUES ('Http Libre')")
	s.exec("INSERT INTO categories (name) VALUES ('Http Celulares')")
	s.exec("INSERT INTO brands (name) VALUES ('Http Samsung')")
	s.exec(`INSERT INTO products (category_id, brand_id, tax_class_id, name)
		SELECT c.id, b.id, t.id, 'Http A15' FROM categories c, brands b, tax_classes t WHERE c.name = 'Http Celulares' AND b.name = 'Http Samsung' AND t.code = 'standard'`)
	s.exec("INSERT INTO product_variants (product_id, sku, name, tracking) SELECT id, 'HTTP-1', '128 GB', 'unit' FROM products WHERE name = 'Http A15'")
	return s
}

// expand pone en una ruta o en un cuerpo los identificadores reales.
func (s server) expand(text string) string {
	replace := func(name, from string, args ...any) {
		if strings.Contains(text, "{"+name+"}") {
			text = strings.ReplaceAll(text, "{"+name+"}", s.publicID(from, args...).String())
		}
	}
	for _, name := range []string{"Centro", "Norte"} {
		replace(name, "branches WHERE name = $1", "Http "+name)
	}
	for _, code := range []string{"ZZH1", "ZZH2", "ZZH3", "ZZH4", "ZZH5"} {
		replace(code, "devices WHERE code = $1", code)
	}
	for _, person := range people {
		replace(person, "employees WHERE username = $1", username(person))
		replace("sesión de "+person, "sessions WHERE employee_id = (SELECT id FROM employees WHERE username = $1) ORDER BY id LIMIT 1", username(person))
	}
	replace("puesto de cajero", "roles WHERE code = 'cashier'")
	replace("puesto libre", "roles WHERE name = 'Http Libre'")
	replace("categoría", "categories WHERE name = 'Http Celulares'")
	replace("marca", "brands WHERE name = 'Http Samsung'")
	replace("impuesto", "tax_classes WHERE code = 'standard'")
	replace("producto", "products WHERE name = 'Http A15'")
	replace("presentación", "product_variants WHERE sku = 'HTTP-1'")
	return strings.ReplaceAll(text, "{nada}", uuid.NewString())
}

func (s server) signInPOS(person, device string) string {
	s.t.Helper()
	res := s.callPOS("POST", "/pos/session", "", `{"device_credential":"`+device+`","username":"`+username(person)+`","password":"`+password+`"}`)
	var body struct{ Token string }
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || res.Code != http.StatusCreated || body.Token == "" {
		s.t.Fatalf("ingreso de %s en %s: %d %s", person, device, res.Code, res.Body)
	}
	return body.Token
}

// attempt ejecuta fn y deshace lo que haya cambiado, para que la siguiente persona encuentre la tienda igual.
func (s server) attempt(fn func()) {
	s.t.Helper()
	s.exec("SAVEPOINT attempt")
	fn()
	s.exec("ROLLBACK TO SAVEPOINT attempt")
}

const (
	forbidden = "403 forbidden"
	hidden    = "404 not_found"
	temporary = "403 password_change_required"
)

// onlyOwner es lo que se espera de una ruta que solo usa la dueña o el dueño.
func onlyOwner(want string) [4]string { return [4]string{want, forbidden, forbidden, forbidden} }

// editors es lo que se espera de una ruta que cambia el catálogo; anyone, de una que solo lo muestra.
func editors(want string) [4]string { return [4]string{want, want, forbidden, forbidden} }
func anyone(want string) [4]string  { return [4]string{want, want, want, want} }

// Cada puesto contra cada ruta de administración, con objetos de su sucursal, de otra y que no existen.
func TestRoutesByRole(t *testing.T) {
	routes := []struct {
		operation, method, path, body string
		// dueña, cajero de Centro, empleado de Centro y alguien sin sucursal
		want [4]string
	}{
		{"list-branches", "GET", "/branches", "", [4]string{"200", forbidden, forbidden, forbidden}},
		{"create-branch", "POST", "/branches", `{"name":"Http Sur"}`, [4]string{"201", forbidden, forbidden, forbidden}},
		{"update-branch", "PATCH", "/branches/{Centro}", `{"name":"Http Este"}`, [4]string{"200", forbidden, forbidden, hidden}},
		{"update-branch", "PATCH", "/branches/{Norte}", `{"is_active":false}`, [4]string{"200", hidden, hidden, hidden}},
		{"update-branch", "PATCH", "/branches/{nada}", `{"is_active":false}`, [4]string{hidden, hidden, hidden, hidden}},
		{"list-devices", "GET", "/devices", "", [4]string{"200", "200", forbidden, forbidden}},
		{"authorize-device", "POST", "/devices/{ZZH3}/authorization", `{"branch_id":"{Centro}"}`, [4]string{"204", forbidden, forbidden, hidden}},
		{"authorize-device", "POST", "/devices/{ZZH5}/authorization", `{"branch_id":"{Centro}"}`, [4]string{"204", hidden, hidden, hidden}},
		{"authorize-device", "POST", "/devices/{ZZH3}/authorization", `{"branch_id":"{nada}"}`, [4]string{hidden, forbidden, forbidden, hidden}},
		{"authorize-device", "POST", "/devices/{ZZH1}/authorization", `{"branch_id":"{Centro}"}`, [4]string{"409 device_status_conflict", forbidden, forbidden, hidden}},
		{"authorize-device", "POST", "/devices/{nada}/authorization", `{"branch_id":"{Centro}"}`, [4]string{hidden, hidden, hidden, hidden}},
		{"move-device", "PUT", "/devices/{ZZH1}/branch", `{"branch_id":"{Norte}"}`, [4]string{"204", forbidden, forbidden, hidden}},
		{"move-device", "PUT", "/devices/{ZZH4}/branch", `{"branch_id":"{Centro}"}`, [4]string{"204", hidden, hidden, hidden}},
		{"move-device", "PUT", "/devices/{nada}/branch", `{"branch_id":"{Centro}"}`, [4]string{hidden, hidden, hidden, hidden}},
		{"revoke-device", "POST", "/devices/{ZZH1}/revocation", "", [4]string{"204", "204", forbidden, hidden}},
		{"revoke-device", "POST", "/devices/{ZZH4}/revocation", "", [4]string{"204", hidden, hidden, hidden}},
		{"revoke-device", "POST", "/devices/{nada}/revocation", "", [4]string{hidden, hidden, hidden, hidden}},
		// Personas y puestos: a los demás ni se les dice si lo que piden existe.
		{"list-employees", "GET", "/employees", "", onlyOwner("200")},
		{"create-employee", "POST", "/employees", `{"full_name":"Eva","username":"http.eva"}`, onlyOwner("201")},
		{"create-employee", "POST", "/employees", `{"full_name":"Eva","username":"http.cajero"}`, onlyOwner("409 username_taken")},
		{"update-employee", "PATCH", "/employees/{empleado}", `{"full_name":"Luis"}`, onlyOwner("204")},
		{"update-employee", "PATCH", "/employees/{nada}", `{"full_name":"Luis"}`, onlyOwner(hidden)},
		{"deactivate-employee", "POST", "/employees/{empleado}/deactivation", "", onlyOwner("204")},
		{"deactivate-employee", "POST", "/employees/{dueña}/deactivation", "", onlyOwner("409 own_account")},
		{"deactivate-employee", "POST", "/employees/{nada}/deactivation", "", onlyOwner(hidden)},
		{"reactivate-employee", "POST", "/employees/{empleado}/reactivation", "", onlyOwner("409 employee_status_conflict")},
		{"reactivate-employee", "POST", "/employees/{nada}/reactivation", "", onlyOwner(hidden)},
		{"reset-employee-password", "POST", "/employees/{empleado}/temporary-password", "", onlyOwner("200")},
		{"reset-employee-password", "POST", "/employees/{dueña}/temporary-password", "", onlyOwner("409 own_account")},
		{"reset-employee-password", "POST", "/employees/{nada}/temporary-password", "", onlyOwner(hidden)},
		{"assign-employee", "PUT", "/employees/{empleado}/branches/{Norte}", `{"role_id":"{puesto de cajero}"}`, onlyOwner("204")},
		{"assign-employee", "PUT", "/employees/{dueña}/branches/{Norte}", `{"role_id":"{puesto de cajero}"}`, onlyOwner("409 owner_without_role")},
		{"assign-employee", "PUT", "/employees/{nada}/branches/{Norte}", `{"role_id":"{puesto de cajero}"}`, onlyOwner(hidden)},
		{"assign-employee", "PUT", "/employees/{empleado}/branches/{nada}", `{"role_id":"{puesto de cajero}"}`, onlyOwner(hidden)},
		{"assign-employee", "PUT", "/employees/{empleado}/branches/{Norte}", `{"role_id":"{nada}"}`, onlyOwner(hidden)},
		{"unassign-employee", "DELETE", "/employees/{empleado}/branches/{Centro}", "", onlyOwner("204")},
		{"unassign-employee", "DELETE", "/employees/{empleado}/branches/{Norte}", "", onlyOwner(hidden)},
		{"list-employee-sessions", "GET", "/employees/{empleado}/sessions", "", onlyOwner("200")},
		{"list-employee-sessions", "GET", "/employees/{nada}/sessions", "", onlyOwner(hidden)},
		{"close-employee-session", "DELETE", "/employees/{empleado}/sessions/{sesión de empleado}", "", onlyOwner("204")},
		{"close-employee-session", "DELETE", "/employees/{empleado}/sessions/{sesión de cajero}", "", onlyOwner(hidden)},
		{"close-employee-sessions", "DELETE", "/employees/{empleado}/sessions", "", onlyOwner("204")},
		{"close-employee-sessions", "DELETE", "/employees/{nada}/sessions", "", onlyOwner(hidden)},
		{"list-roles", "GET", "/roles", "", onlyOwner("200")},
		{"create-role", "POST", "/roles", `{"name":"Http Técnico","permissions":["device.revoke"]}`, onlyOwner("201")},
		{"update-role", "PATCH", "/roles/{puesto libre}", `{"is_active":false}`, onlyOwner("200")},
		{"update-role", "PATCH", "/roles/{puesto de cajero}", `{"is_active":false}`, onlyOwner("409 role_in_use")},
		{"update-role", "PATCH", "/roles/{puesto de cajero}", `{"permissions":[]}`, onlyOwner("200")},
		{"update-role", "PATCH", "/roles/{nada}", `{"permissions":[]}`, onlyOwner(hidden)},
		// Catálogo: a quien no lo edita no se le dice si lo que pide existe.
		{"list-categories", "GET", "/categories", "", anyone("200")},
		{"create-category", "POST", "/categories", `{"name":"Http Micas"}`, editors("201")},
		{"create-category", "POST", "/categories", `{"name":"HTTP celulares"}`, editors("409 category_name_taken")},
		{"update-category", "PATCH", "/categories/{categoría}", `{"is_active":false}`, editors("200")},
		{"update-category", "PATCH", "/categories/{nada}", `{"is_active":false}`, editors(hidden)},
		{"list-brands", "GET", "/brands", "", anyone("200")},
		{"create-brand", "POST", "/brands", `{"name":"Http Xiaomi"}`, editors("201")},
		{"create-brand", "POST", "/brands", `{"name":"HTTP samsung"}`, editors("409 brand_name_taken")},
		{"update-brand", "PATCH", "/brands/{marca}", `{"is_active":false}`, editors("200")},
		{"update-brand", "PATCH", "/brands/{nada}", `{"is_active":false}`, editors(hidden)},
		{"list-tax-classes", "GET", "/tax-classes", "", anyone("200")},
		{"list-products", "GET", "/products?search=http", "", anyone("200")},
		{"get-product", "GET", "/products/{producto}", "", anyone("200")},
		{"get-product", "GET", "/products/{nada}", "", anyone(hidden)},
		{"create-product", "POST", "/products", `{"name":"Http A16","category_id":"{categoría}","tax_class_id":"{impuesto}","variants":[{"tracking":"unit"}]}`, editors("201")},
		{"create-product", "POST", "/products", `{"name":"Http A16","category_id":"{nada}","tax_class_id":"{impuesto}","variants":[{"tracking":"unit"}]}`, editors(hidden)},
		{"update-product", "PATCH", "/products/{producto}", `{"is_active":false}`, editors("200")},
		{"update-product", "PATCH", "/products/{nada}", `{"is_active":false}`, editors(hidden)},
		{"create-variant", "POST", "/products/{producto}/variants", `{"name":"256 GB","tracking":"unit"}`, editors("201")},
		{"create-variant", "POST", "/products/{nada}/variants", `{"name":"256 GB","tracking":"unit"}`, editors(hidden)},
		{"update-variant", "PATCH", "/variants/{presentación}", `{"is_active":false}`, editors("200")},
		{"update-variant", "PATCH", "/variants/{nada}", `{"is_active":false}`, editors(hidden)},
	}
	s := newShop(t)
	tokens := map[string]string{}
	for _, person := range people {
		tokens[person] = s.signIn(person)
	}
	onPOS := s.signInPOS("dueña", "ZZH1")
	tested := map[string]bool{}
	for _, route := range routes {
		tested[route.operation] = true
		path, body := s.expand(route.path), s.expand(route.body)
		check := func(who, want string, res *httptest.ResponseRecorder) {
			t.Helper()
			if got := s.answer(res); got != want {
				t.Errorf("%s %s %s como %s: %s, se esperaba %s", route.method, route.path, route.body, who, got, want)
			}
		}
		for i, person := range []string{"dueña", "cajero", "empleado", "sin sucursal"} {
			s.attempt(func() { check(person, route.want[i], s.call(route.method, path, tokens[person], body)) })
		}
		check("clave temporal", temporary, s.call(route.method, path, tokens["clave temporal"], body))
		s.attempt(func() {
			s.exec("UPDATE employees SET temporary_password_expires_at = now() + interval '1 hour' WHERE username = $1", username("dueña"))
			check("la dueña con clave temporal", temporary, s.call(route.method, path, tokens["dueña"], body))
		})
		check("nadie", "401 session_required", s.call(route.method, path, "", body))
		// En el POS basta un PIN de 4 números: ni la dueña administra desde ahí.
		check("la dueña desde el POS", "401 session_required", s.callPOS(route.method, path, onPOS, body))
	}
	// Una ruta nueva de administración sin su fila en la matriz falla aquí.
	for _, op := range contract(t) {
		if len(op.Security) == 1 && op.Security[0][sessionCookie] != nil && !tested[op.OperationID] {
			t.Errorf("falta %s en la matriz", op.OperationID)
		}
	}
}

// answer resume una respuesta: el estado y, si es un error, su código.
func (s server) answer(res *httptest.ResponseRecorder) string {
	s.t.Helper()
	if res.Code < 400 {
		return strconv.Itoa(res.Code)
	}
	return strconv.Itoa(res.Code) + " " + s.code(res)
}

func TestPOSRoutesByRole(t *testing.T) {
	s := newShop(t)
	signIn := func(device string) string {
		return `{"device_credential":"` + device + `","username":"{persona}","password":"` + password + `"}`
	}
	enroll := func(platform string) string {
		return `{"username":"{persona}","password":"` + password + `","name":"Equipo nuevo","platform":"` + platform + `"}`
	}
	for _, route := range []struct {
		path, body string
		// dueña, cajero de Centro, empleado de Centro, alguien sin sucursal y quien tiene una clave temporal en Centro
		want [5]string
	}{
		{"/pos/device", enroll("android"), [5]string{"201", "201", "201", forbidden, temporary}},
		{"/pos/device", enroll("ios"), [5]string{"422 unprocessable_entity", "422 unprocessable_entity", "422 unprocessable_entity", "422 unprocessable_entity", "422 unprocessable_entity"}},
		{"/pos/session", signIn("ZZH1"), [5]string{"201", "201", "201", forbidden, "201"}},
		{"/pos/session", signIn("ZZH4"), [5]string{"201", forbidden, forbidden, forbidden, forbidden}},
		{"/pos/session", signIn("ZZH3"), [5]string{"403 device_pending", "403 device_pending", "403 device_pending", "403 device_pending", "403 device_pending"}},
		{"/pos/session", signIn("inventada"), [5]string{"403 device_revoked", "403 device_revoked", "403 device_revoked", "403 device_revoked", "403 device_revoked"}},
	} {
		for i, person := range people {
			s.attempt(func() {
				res := s.callPOS("POST", route.path, "", strings.ReplaceAll(route.body, "{persona}", username(person)))
				if got := s.answer(res); got != route.want[i] {
					t.Errorf("%s %s como %s: %s, se esperaba %s", route.path, route.body, person, got, route.want[i])
				}
			})
		}
	}

	// Quien lleva el celular a otra sucursal. Luis es el empleado, que además trabaja en Norte.
	s.exec("INSERT INTO employee_branches (employee_id, branch_id, role_id) SELECT e.id, b.id, r.id FROM employees e, branches b, roles r WHERE e.username = $1 AND b.name = 'Http Norte' AND r.code = 'seller'", username("empleado"))
	for _, tt := range []struct{ person, device, target, want string }{
		{"dueña", "ZZH1", "{Norte}", forbidden},
		{"dueña", "ZZH2", "{Norte}", "204"},
		{"empleado", "ZZH2", "{Norte}", "204"},
		{"empleado", "ZZH1", "{Norte}", forbidden},
		{"cajero", "ZZH2", "{Norte}", hidden},
		{"cajero", "ZZH2", "{nada}", hidden},
		{"clave temporal", "ZZH2", "{Centro}", temporary},
	} {
		s.attempt(func() {
			res := s.callPOS("PUT", "/pos/device/branch", s.signInPOS(tt.person, tt.device), s.expand(`{"branch_id":"`+tt.target+`"}`))
			if got := s.answer(res); got != tt.want {
				t.Errorf("%s lleva %s a %s: %s, se esperaba %s", tt.person, tt.device, tt.target, got, tt.want)
			}
		})
	}
	// La sesión web no sirve en las rutas del POS.
	res := s.call("PUT", "/pos/device/branch", s.signIn("dueña"), s.expand(`{"branch_id":"{Norte}"}`))
	if got := s.code(res); res.Code != http.StatusUnauthorized || got != "session_required" {
		t.Errorf("con la cookie de la web: %d %q", res.Code, got)
	}
}

// Estrenar un equipo: la credencial que entrega el alta es la que sirve después de autorizarlo.
func TestNewDeviceOverHTTP(t *testing.T) {
	s := newShop(t)
	owner := s.signIn("dueña")
	for _, platform := range []string{"windows", "android"} {
		res := s.callPOS("POST", "/pos/device", "", `{"username":"http.cajero","password":"`+password+`","name":"Nuevo `+platform+`","platform":"`+platform+`"}`)
		var enrolled struct {
			Credential string `json:"device_credential"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &enrolled); err != nil || res.Code != http.StatusCreated || enrolled.Credential == "" {
			t.Fatalf("alta: %d %s", res.Code, res.Body)
		}
		if got := res.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q", got)
		}
		signIn := `{"device_credential":"` + enrolled.Credential + `","username":"http.cajero","password":"` + password + `"}`
		if got := s.answer(s.callPOS("POST", "/pos/session", "", signIn)); got != "403 device_pending" {
			t.Errorf("antes de autorizarlo: %s", got)
		}
		id := s.publicID("devices WHERE credential_hash = $1", token.Hash(enrolled.Credential))
		if got := s.answer(s.call("POST", "/devices/"+id.String()+"/authorization", owner, s.expand(`{"branch_id":"{Centro}"}`))); got != "204" {
			t.Errorf("autorizarlo: %s", got)
		}
		var body struct {
			Token  string
			Device deviceBody
		}
		res = s.callPOS("POST", "/pos/session", "", signIn)
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || res.Code != http.StatusCreated {
			t.Fatalf("ingreso: %d %s", res.Code, res.Body)
		}
		res = s.callPOS("GET", "/session", body.Token, "")
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || body.Device.ID != id || body.Device.Platform != platform || body.Device.Status != "active" {
			t.Errorf("sesión en el equipo nuevo = %s", res.Body)
		}
	}
}

// Quien recibió una clave temporal pone la suya en el POS y sigue en la misma sesión.
func TestTemporaryPasswordOnPOS(t *testing.T) {
	s := newShop(t)
	token := s.signInPOS("clave temporal", "ZZH2")
	for _, mustChange := range []bool{true, false} {
		res := s.callPOS("GET", "/session", token, "")
		var body struct {
			MustChangePassword bool `json:"must_change_password"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || res.Code != http.StatusOK || body.MustChangePassword != mustChange {
			t.Errorf("sesión = %d %s, se esperaba must_change_password %v", res.Code, res.Body, mustChange)
		}
		if mustChange {
			if got := s.answer(s.callPOS("PUT", "/session/password", token, `{"current_password":"`+password+`","new_password":"otra-clave-larga"}`)); got != "204" {
				t.Errorf("poner la suya: %s", got)
			}
		}
	}
}

// El turno de la caja: ingresar, poner el PIN, dejar el puesto y volver.
func TestPOSSessionOverHTTP(t *testing.T) {
	s := newShop(t)
	type opened struct {
		Token     string
		ExpiresAt time.Time `json:"expires_at"`
	}
	read := func(res *httptest.ResponseRecorder) (o opened) {
		t.Helper()
		if err := json.Unmarshal(res.Body.Bytes(), &o); err != nil || res.Code != http.StatusCreated {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
		if res.Header().Get("Cache-Control") != "no-store" || len(res.Result().Cookies()) != 0 {
			t.Errorf("cabeceras = %v", res.Header())
		}
		return o
	}
	cajero := read(s.callPOS("POST", "/pos/session", "", `{"device_credential":"ZZH1","username":"http.cajero","password":"`+password+`"}`))
	var expires time.Time
	if err := s.tx.QueryRow(t.Context(), "SELECT now() + interval '12 hours'").Scan(&expires); err != nil || !cajero.ExpiresAt.Equal(expires) {
		t.Errorf("vence el %v, se esperaba %v, %v", cajero.ExpiresAt, expires, err)
	}
	if res := s.callPOS("PUT", "/session/pin", cajero.Token, `{"password":"`+password+`","pin":"`+pin+`"}`); res.Code != http.StatusNoContent {
		t.Fatalf("poner el PIN: %d %s", res.Code, res.Body)
	}
	s.signInPOS("empleado", "ZZH1")
	change := func(person, pin string) *httptest.ResponseRecorder {
		return s.callPOS("POST", "/pos/session/switch", "", `{"device_credential":"ZZH1","username":"`+username(person)+`","pin":"`+pin+`"}`)
	}
	back := read(change("cajero", pin))
	if back.Token == cajero.Token || !back.ExpiresAt.Equal(cajero.ExpiresAt) {
		t.Errorf("al volver: %+v, antes %+v", back, cajero)
	}
	for _, tt := range []struct{ person, pin, want string }{
		{"cajero", "1470", "401 invalid_credentials"},
		{"empleado", pin, "403 password_sign_in_required"},
		{"dueña", pin, "403 password_sign_in_required"},
	} {
		res := change(tt.person, tt.pin)
		if got := s.answer(res); got != tt.want || strings.Contains(res.Body.String(), tt.pin) {
			t.Errorf("%s con %s: %s %s, se esperaba %s", tt.person, tt.pin, got, res.Body, tt.want)
		}
	}
	// Bloqueado responde lo mismo que un PIN incorrecto.
	s.exec("UPDATE employees SET pin_locked_until = now() + interval '1 minute' WHERE username = 'http.cajero'")
	res := change("cajero", pin)
	if got := s.answer(res); got != "401 invalid_credentials" {
		t.Errorf("con el PIN bloqueado: %s", got)
	}

	if res := s.callPOS("DELETE", "/session", back.Token, ""); res.Code != http.StatusNoContent {
		t.Errorf("cerrar sesión: %d %s", res.Code, res.Body)
	}
	if res := s.callPOS("GET", "/session", back.Token, ""); res.Code != http.StatusUnauthorized {
		t.Errorf("la sesión cerrada todavía sirve: %d", res.Code)
	}
}

// La sesión dice qué puede hacer la persona en cada sucursal y, en el POS, en qué equipo está.
func TestGetSessionPermissionsAndDevice(t *testing.T) {
	s := newShop(t)
	// El cajero de Centro es empleado en Norte: ahí no puede bloquear equipos.
	s.exec("INSERT INTO employee_branches (employee_id, branch_id, role_id) SELECT e.id, b.id, r.id FROM employees e, branches b, roles r WHERE e.username = 'http.cajero' AND b.name = 'Http Norte' AND r.code = 'seller'")
	type branch struct {
		Name        string
		Permissions []string
	}
	type body struct {
		Device   *deviceBody
		Branches []branch
	}
	read := func(res *httptest.ResponseRecorder) (b body) {
		t.Helper()
		if err := json.Unmarshal(res.Body.Bytes(), &b); err != nil || res.Code != http.StatusOK {
			t.Fatalf("%d %s", res.Code, res.Body)
		}
		return b
	}
	cashier, none := []string{"catalog.edit", "device.revoke"}, []string{}
	for person, want := range map[string][]branch{
		"dueña":    {{"Http Centro", cashier}, {"Http Norte", cashier}},
		"cajero":   {{"Http Centro", cashier}, {"Http Norte", none}},
		"empleado": {{"Http Centro", none}},
	} {
		web := read(s.call("GET", "/session", s.signIn(person), ""))
		onPOS := read(s.callPOS("GET", "/session", s.signInPOS(person, "ZZH2"), ""))
		for from, session := range map[string]body{"web": web, "POS": onPOS} {
			// La base de desarrollo puede tener otras sucursales.
			got := slices.DeleteFunc(session.Branches, func(b branch) bool { return !strings.HasPrefix(b.Name, "Http ") })
			// Una lista vacía, no nula: el cliente la recorre sin preguntar.
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s en %s: %+v, se esperaba %+v", person, from, got, want)
			}
		}
		if web.Device != nil {
			t.Errorf("%s: la sesión web dice estar en %+v", person, web.Device)
		}
		d := onPOS.Device
		if d == nil || d.ID != s.publicID("devices WHERE code = 'ZZH2'") || d.BranchID != s.publicID("branches WHERE name = 'Http Centro'") ||
			d.Code != "ZZH2" || d.Name != "Equipo ZZH2" || d.Platform != "android" || d.Status != "active" || d.LastSeenAt == nil {
			t.Errorf("%s: equipo = %+v", person, d)
		}
	}
}

func TestBranchAndDeviceBodies(t *testing.T) {
	s := newShop(t)
	owner := s.signIn("dueña")
	var created, updated branchBody
	res := s.call("POST", "/branches", owner, `{"name":" Http  Sur "}`)
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil || created != (branchBody{s.publicID("branches WHERE name = 'Http Sur'"), "Http Sur", true}) {
		t.Errorf("creada = %s, %v", res.Body, err)
	}
	res = s.call("PATCH", "/branches/"+created.ID.String(), owner, `{"is_active":false}`)
	if err := json.Unmarshal(res.Body.Bytes(), &updated); err != nil || updated != (branchBody{created.ID, "Http Sur", false}) {
		t.Errorf("desactivada = %s, %v", res.Body, err)
	}
	var branches struct{ Branches []branchBody }
	res = s.call("GET", "/branches", owner, "")
	if err := json.Unmarshal(res.Body.Bytes(), &branches); err != nil || !slices.Contains(branches.Branches, updated) {
		t.Errorf("sucursales = %s, %v", res.Body, err)
	}

	var devices struct{ Devices []deviceBody }
	res = s.call("GET", "/devices", s.signIn("cajero"), "")
	if err := json.Unmarshal(res.Body.Bytes(), &devices); err != nil {
		t.Fatal(err)
	}
	centro := s.publicID("branches WHERE name = 'Http Centro'")
	want := []deviceBody{
		{s.publicID("devices WHERE code = 'ZZH1'"), centro, "ZZH1", "Equipo ZZH1", "windows", "active", nil},
		{s.publicID("devices WHERE code = 'ZZH2'"), centro, "ZZH2", "Equipo ZZH2", "android", "active", nil},
		{s.publicID("devices WHERE code = 'ZZH3'"), centro, "ZZH3", "Equipo ZZH3", "android", "pending", nil},
	}
	if !slices.Equal(devices.Devices, want) || strings.Contains(res.Body.String(), "credential") {
		t.Errorf("equipos del cajero = %s", res.Body)
	}

	for _, tt := range []struct{ method, path, body, want string }{
		{"POST", "/branches", `{"name":"HTTP centro"}`, "409 branch_name_taken"},
		{"POST", "/branches", `{"name":" "}`, "422 invalid_name"},
		{"POST", "/branches", `{"name":"Cen\u0000tro"}`, "422 invalid_name"},
		{"PATCH", "/branches/{Centro}", `{"name":"http NORTE"}`, "409 branch_name_taken"},
		{"PATCH", "/branches/1", `{"is_active":false}`, "422 unprocessable_entity"},
	} {
		s.attempt(func() {
			res := s.call(tt.method, s.expand(tt.path), owner, tt.body)
			if got := s.answer(res); got != tt.want {
				t.Errorf("%s %s %s: %s, se esperaba %s", tt.method, tt.path, tt.body, got, tt.want)
			}
		})
	}
}

package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/products"
)

const (
	webOrigin = "https://tienda.example"
	password  = "una-clave-larga"
)

// people son las personas de prueba: los tres puestos, alguien sin sucursal y quien tiene una clave temporal.
var people = []string{"dueña", "cajero", "empleado", "sin sucursal", "clave temporal"}

func username(person string) string {
	return "http." + strings.NewReplacer("ñ", "n", " ", "-").Replace(person)
}

type server struct {
	http.Handler
	t  *testing.T
	tx pgx.Tx
}

func newServer(t *testing.T) server {
	t.Helper()
	tx := dbtest.Begin(t)
	dbtest.InitialRoles(t, tx)
	s := server{New(nil, access.New(nil).Bind(tx), products.New(nil).Bind(tx), webOrigin), t, tx}
	s.exec("INSERT INTO branches (name) VALUES ('Http Centro'), ('Http Norte')")
	for _, person := range people {
		s.exec(`INSERT INTO employees (full_name, username, password_hash, is_owner, temporary_password_expires_at)
			VALUES ($1, $2, $3, $1 = 'dueña', CASE $1 WHEN 'clave temporal' THEN now() + interval '1 hour' END)`, person, username(person), dbtest.SecretHash(password))
	}
	const job = `INSERT INTO employee_branches (employee_id, branch_id, role_id)
		SELECT e.id, b.id, r.id FROM employees e, branches b, roles r WHERE e.username = $1 AND b.name = 'Http Centro' AND r.code = $2`
	s.exec(job, username("cajero"), "cashier")
	s.exec(job, username("empleado"), "seller")
	s.exec(job, username("clave temporal"), "seller")
	return s
}

func (s server) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.tx.Exec(s.t.Context(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s server) publicID(from string, args ...any) (id uuid.UUID) {
	s.t.Helper()
	if err := s.tx.QueryRow(s.t.Context(), "SELECT public_id FROM "+from, args...).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// callPOS pide como lo hace el POS. token vacío: sin sesión.
func (s server) callPOS(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return s.do(req)
}

// call pide como lo hace el navegador desde la web de la tienda. token vacío: sin cookie.
func (s server) call(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", webOrigin)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "session", Value: token})
	}
	return s.do(req)
}

func (s server) do(req *http.Request) *httptest.ResponseRecorder {
	res := httptest.NewRecorder()
	s.ServeHTTP(res, req)
	return res
}

func (s server) signIn(person string) string {
	s.t.Helper()
	res := s.call("POST", "/session", "", `{"username":"`+username(person)+`","password":"`+password+`"}`)
	if res.Code != http.StatusNoContent || len(res.Result().Cookies()) != 1 {
		s.t.Fatalf("ingreso de %s: %d %s", person, res.Code, res.Body)
	}
	return res.Result().Cookies()[0].Value
}

// code devuelve el código de un error y comprueba su forma.
func (s server) code(res *httptest.ResponseRecorder) string {
	s.t.Helper()
	if res.Body.Len() == 0 {
		return ""
	}
	var body struct {
		Status        int       `json:"status"`
		Code          string    `json:"code"`
		CorrelationID uuid.UUID `json:"correlation_id"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		s.t.Fatalf("%s: %v", res.Body, err)
	}
	if res.Code >= 400 && (body.Status != res.Code || body.CorrelationID == uuid.Nil) {
		s.t.Errorf("error sin estado o sin correlación: %s", res.Body)
	}
	return body.Code
}

// Cada persona contra cada ruta sobre uno mismo, en la web y en el POS: el puesto no cambia el resultado.
func TestSessionRoutesByRole(t *testing.T) {
	const newPassword = "otra-clave-larga"
	routes := []struct {
		method, path, body string
		status             int
		temporary          bool // también responde a quien tiene una clave temporal
	}{
		{"GET", "/session", "", http.StatusOK, true},
		{"PUT", "/session/pin", `{"password":"` + password + `","pin":"2580"}`, http.StatusNoContent, false},
		{"PUT", "/session/password", `{"current_password":"` + password + `","new_password":"` + newPassword + `"}`, http.StatusNoContent, true},
		{"DELETE", "/session", "", http.StatusNoContent, true},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			s := newShop(t)
			for _, person := range people {
				want, code := route.status, ""
				if person == "clave temporal" && !route.temporary {
					want, code = http.StatusForbidden, "password_change_required"
				}
				check := func(from string, res *httptest.ResponseRecorder) {
					t.Helper()
					if got := s.code(res); res.Code != want || got != code {
						t.Errorf("%s en %s: %d %q, se esperaba %d %q", person, from, res.Code, got, want, code)
					}
					if res.Header().Get("Cache-Control") != "no-store" {
						t.Errorf("%s en %s: la respuesta privada se puede guardar en caché", person, from)
					}
				}
				s.attempt(func() { check("la web", s.call(route.method, route.path, s.signIn(person), route.body)) })
				if person == "sin sucursal" {
					continue // No puede ingresar en el POS.
				}
				s.attempt(func() { check("el POS", s.callPOS(route.method, route.path, s.signInPOS(person, "ZZH1"), route.body)) })
			}
			for name, token := range map[string]string{"sin cookie": "", "cookie inventada": "ABCDEFGHIJKLMNOPQRSTUVWXYZ"} {
				res := s.call(route.method, route.path, token, route.body)
				if got := s.code(res); res.Code != http.StatusUnauthorized || got != "session_required" {
					t.Errorf("%s: %d %q", name, res.Code, got)
				}
			}
		})
	}
}

func TestGetSession(t *testing.T) {
	s := newServer(t)
	s.exec("UPDATE roles SET name = 'Puesto ' || code WHERE code IN ('cashier', 'seller')")
	s.exec("UPDATE employees SET pin_hash = 'x' WHERE username = $1", username("cajero"))
	for _, tt := range []struct {
		person                      string
		isOwner, hasPIN, mustChange bool
		centroRole                  string
		seesCentro, seesNorte       bool
	}{
		{person: "dueña", isOwner: true, seesCentro: true, seesNorte: true},
		{person: "cajero", hasPIN: true, centroRole: "Puesto cashier", seesCentro: true},
		{person: "empleado", centroRole: "Puesto seller", seesCentro: true},
		{person: "sin sucursal"},
		{person: "clave temporal", mustChange: true, centroRole: "Puesto seller", seesCentro: true},
	} {
		t.Run(tt.person, func(t *testing.T) {
			res := s.call("GET", "/session", s.signIn(tt.person), "")
			var body struct {
				Employee struct {
					ID       uuid.UUID `json:"id"`
					FullName string    `json:"full_name"`
					Username string    `json:"username"`
					IsOwner  bool      `json:"is_owner"`
					HasPIN   bool      `json:"has_pin"`
				} `json:"employee"`
				MustChangePassword bool `json:"must_change_password"`
				Branches           []struct {
					ID         uuid.UUID `json:"id"`
					Name, Role string
				} `json:"branches"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Employee.FullName != tt.person || body.Employee.Username != username(tt.person) || body.Employee.ID != s.publicID("employees WHERE username = $1", username(tt.person)) ||
				body.Employee.IsOwner != tt.isOwner || body.Employee.HasPIN != tt.hasPIN || body.MustChangePassword != tt.mustChange {
				t.Errorf("respuesta = %s", res.Body)
			}
			if body.Branches == nil {
				t.Error("branches es nulo, se esperaba una lista")
			}
			roles := map[string]string{}
			for _, b := range body.Branches {
				roles[b.Name] = b.Role
				if b.ID != s.publicID("branches WHERE name = $1", b.Name) {
					t.Errorf("sucursal %s con el identificador %s, que no es el suyo", b.Name, b.ID)
				}
			}
			centro, seesCentro := roles["Http Centro"]
			_, seesNorte := roles["Http Norte"]
			if seesCentro != tt.seesCentro || seesNorte != tt.seesNorte || centro != tt.centroRole {
				t.Errorf("sucursales = %v", roles)
			}
			for _, secret := range []string{"password_hash", "pin_hash", "token", "argon2"} {
				if strings.Contains(res.Body.String(), secret) {
					t.Errorf("la respuesta contiene %q", secret)
				}
			}
		})
	}
}

func TestSessionCookie(t *testing.T) {
	s := newServer(t)
	body := `{"username":"` + username("cajero") + `","password":"` + password + `"}`
	cookie := s.call("POST", "/session", "", body).Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Errorf("cookie = %+v", cookie)
	}
	// Con el reloj de la base, que es el que fija el vencimiento.
	var expires time.Time
	if err := s.tx.QueryRow(t.Context(), "SELECT date_trunc('second', now() + interval '168 hours')").Scan(&expires); err != nil {
		t.Fatal(err)
	}
	if !cookie.Expires.Equal(expires) {
		t.Errorf("la cookie vence el %v, se esperaban 7 días: %v", cookie.Expires, expires)
	}

	closed := s.call("DELETE", "/session", cookie.Value, "").Result().Cookies()[0]
	if closed.Name != cookie.Name || closed.Path != "/" || closed.Value != "" || !closed.Expires.Before(time.Now()) {
		t.Errorf("al cerrar sesión la cookie queda %+v", closed)
	}
	if res := s.call("GET", "/session", cookie.Value, ""); res.Code != http.StatusUnauthorized {
		t.Errorf("la cookie anterior todavía sirve: %d", res.Code)
	}

	// En desarrollo la web va por http y Safari descarta una cookie Secure.
	s.Handler = New(nil, access.New(nil).Bind(s.tx), nil, "http://localhost:5173")
	req := httptest.NewRequest("POST", "/session", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie := s.do(req).Result().Cookies()[0]; cookie.Secure || !cookie.HttpOnly {
		t.Errorf("cookie en desarrollo = %+v", cookie)
	}
}

func TestSessionErrors(t *testing.T) {
	s := newServer(t)
	token := s.signIn("cajero")
	for _, tt := range []struct {
		name, method, path, token, body string
		status                          int
		code                            string
	}{
		{"clave incorrecta", "POST", "/session", "", `{"username":"http.cajero","password":"no-es-la-clave"}`, 401, "invalid_credentials"},
		{"usuario que no existe", "POST", "/session", "", `{"username":"http.nadie","password":"no-es-la-clave"}`, 401, "invalid_credentials"},
		{"sin clave", "POST", "/session", "", `{"username":"http.cajero"}`, 422, "unprocessable_entity"},
		// Los errores de formato señalan el campo sin repetir lo que se escribió.
		{"campo que no existe", "POST", "/session", "", `{"username":"http.cajero","password":"` + password + `","clave":"no-es-la-clave"}`, 422, "unprocessable_entity"},
		{"clave en una lista", "POST", "/session", "", `{"username":"http.cajero","password":["` + password + `"]}`, 422, "unprocessable_entity"},
		{"cuerpo que no es JSON", "POST", "/session", "", `{"password":"` + password + ``, 400, "bad_request"},
		{"clave actual incorrecta", "PUT", "/session/password", token, `{"current_password":"no-es-la-clave","new_password":"otra-clave-larga"}`, 403, "wrong_password"},
		{"clave nueva corta", "PUT", "/session/password", token, `{"current_password":"` + password + `","new_password":"corta"}`, 422, "weak_password"},
		{"la misma clave", "PUT", "/session/password", token, `{"current_password":"` + password + `","new_password":"` + password + `"}`, 422, "same_password"},
		{"PIN obvio", "PUT", "/session/pin", token, `{"password":"` + password + `","pin":"1234"}`, 422, "weak_pin"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := s.call(tt.method, tt.path, tt.token, tt.body)
			if got := s.code(res); res.Code != tt.status || got != tt.code {
				t.Errorf("%d %q, se esperaba %d %q", res.Code, got, tt.status, tt.code)
			}
			if strings.Contains(res.Body.String(), "no-es-la-clave") || strings.Contains(res.Body.String(), password) {
				t.Errorf("la respuesta repite la clave: %s", res.Body)
			}
		})
	}

	// Bloqueado: desde fuera no se distingue de una clave incorrecta; desde su propia sesión, sí.
	s.exec("UPDATE employees SET locked_until = now() + interval '1 minute' WHERE username = 'http.cajero'")
	res := s.call("POST", "/session", "", `{"username":"http.cajero","password":"`+password+`"}`)
	if got := s.code(res); res.Code != 401 || got != "invalid_credentials" {
		t.Errorf("ingreso bloqueado: %d %q", res.Code, got)
	}
	res = s.call("PUT", "/session/pin", token, `{"password":"`+password+`","pin":"2580"}`)
	if got := s.code(res); res.Code != 429 || got != "too_many_attempts" {
		t.Errorf("PIN bloqueado: %d %q", res.Code, got)
	}
}

// Otro sitio web no puede actuar con la cookie de quien ya ingresó.
func TestCrossOrigin(t *testing.T) {
	s := newServer(t)
	token := s.signIn("cajero")
	for _, tt := range []struct {
		name, origin, site string
		status             int
	}{
		{"otro sitio", "https://otro.example", "cross-site", http.StatusForbidden},
		{"otro subdominio de la tienda", "https://blog.tienda.example", "same-site", http.StatusForbidden},
		{"navegador antiguo desde otro sitio", "https://otro.example", "", http.StatusForbidden},
		{"la web de la tienda", webOrigin, "same-site", http.StatusNoContent},
	} {
		// También al ingresar: otro sitio podría abrir aquí la sesión de otra persona.
		for method, body := range map[string]string{"POST": `{"username":"http.cajero","password":"` + password + `"}`, "DELETE": ""} {
			req := httptest.NewRequest(method, "/session", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: "session", Value: token})
			req.Header.Set("Origin", tt.origin)
			if tt.site != "" {
				req.Header.Set("Sec-Fetch-Site", tt.site)
			}
			res := s.do(req)
			if code := s.code(res); res.Code != tt.status || tt.status == http.StatusForbidden && code != "cross_origin_forbidden" {
				t.Errorf("%s, %s: %d %q, se esperaba %d", tt.name, method, res.Code, code, tt.status)
			}
			if allowed := res.Header().Get("Access-Control-Allow-Credentials") == "true"; allowed != (tt.origin == webOrigin) {
				t.Errorf("%s, %s: cookies admitidas por CORS = %v", tt.name, method, allowed)
			}
		}
	}
}

// Cada petición tiene su correlación, la misma en la respuesta, en la auditoría y en el registro de fallos.
// La causa de un fallo interno queda en el registro y no sale en la respuesta.
func TestCorrelation(t *testing.T) {
	s := newServer(t)
	correlationOf := func(res *httptest.ResponseRecorder) (id uuid.UUID) {
		t.Helper()
		body := struct {
			CorrelationID *uuid.UUID `json:"correlation_id"`
		}{&id}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return id
	}
	for range 2 {
		id := correlationOf(s.call("POST", "/session", "", `{"username":"http.cajero","password":"no-es-la-clave"}`))
		var recorded int
		if err := s.tx.QueryRow(t.Context(), "SELECT count(*) FROM audit_log WHERE correlation_id = $1 AND outcome = 'denied'", id).Scan(&recorded); err != nil {
			t.Fatal(err)
		}
		if recorded != 1 {
			t.Errorf("%d rechazos con la correlación de la respuesta, se esperaba 1", recorded)
		}
	}

	token := s.signIn("cajero")
	if err := s.tx.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	res := s.call("GET", "/session", token, "")
	if code := s.code(res); res.Code != http.StatusInternalServerError || code != "internal_error" {
		t.Errorf("con la base caída: %d %q", res.Code, code)
	}
	if strings.Contains(res.Body.String(), pgx.ErrTxClosed.Error()) {
		t.Errorf("la respuesta muestra el error interno: %s", res.Body)
	}
	if !strings.Contains(log.String(), pgx.ErrTxClosed.Error()) || !strings.Contains(log.String(), correlationOf(res).String()) {
		t.Errorf("el registro no tiene la causa o la correlación: %s", log.String())
	}
}

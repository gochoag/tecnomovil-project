package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type pingFunc func(context.Context) error

func (f pingFunc) Ping(ctx context.Context) error { return f(ctx) }

func TestAPI(t *testing.T) {
	const web = "http://localhost:5173"
	up := pingFunc(func(context.Context) error { return nil })
	down := pingFunc(func(context.Context) error { return errors.New("sin conexión") })

	tests := []struct {
		name, method, origin string
		db                   Pinger
		status               int
		allowOrigin          string
	}{
		{"base disponible", "GET", web, up, http.StatusOK, web},
		{"base caída", "GET", web, down, http.StatusServiceUnavailable, web},
		{"origen ajeno", "GET", "https://otro.example", up, http.StatusOK, ""},
		{"origen ajeno que empieza igual", "GET", web + ".otro.example", up, http.StatusOK, ""},
		{"sin origen (POS)", "GET", "", up, http.StatusOK, ""},
		{"preflight de la web", "OPTIONS", web, up, http.StatusNoContent, web},
		{"preflight ajeno", "OPTIONS", "https://otro.example", up, http.StatusMethodNotAllowed, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/ready", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.method == "OPTIONS" {
				req.Header.Set("Access-Control-Request-Method", "POST")
			}
			res := httptest.NewRecorder()
			New(tt.db, nil, web).ServeHTTP(res, req)

			if res.Code != tt.status {
				t.Errorf("estado = %d, se esperaba %d", res.Code, tt.status)
			}
			if got := res.Header().Get("Access-Control-Allow-Origin"); got != tt.allowOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, se esperaba %q", got, tt.allowOrigin)
			}
			// Sin Vary, una caché serviría a la web la respuesta sin permiso que guardó para otro origen.
			if got := res.Header().Get("Vary"); got != "Origin" {
				t.Errorf("Vary = %q", got)
			}
			if down := tt.status == http.StatusServiceUnavailable; strings.Contains(res.Body.String(), `"code":"database_unavailable"`) != down {
				t.Errorf("cuerpo = %s", res.Body)
			}
		})
	}
}

// Sin estas cabeceras, el navegador no deja a la web ingresar, cambiar la clave ni cerrar sesión.
func TestPreflight(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		req := httptest.NewRequest("OPTIONS", "/session", nil)
		req.Header.Set("Origin", webOrigin)
		req.Header.Set("Access-Control-Request-Method", method)
		req.Header.Set("Access-Control-Request-Headers", "content-type")
		res := httptest.NewRecorder()
		New(nil, nil, webOrigin).ServeHTTP(res, req)
		h := res.Header()
		if res.Code != http.StatusNoContent || h.Get("Access-Control-Allow-Origin") != webOrigin ||
			h.Get("Access-Control-Allow-Credentials") != "true" || h.Get("Access-Control-Allow-Headers") != "Content-Type" ||
			!slices.Contains(strings.Split(h.Get("Access-Control-Allow-Methods"), ", "), method) {
			t.Errorf("%s: %d %v", method, res.Code, h)
		}
	}
}

// Lo que no es una ruta también responde con el formato común.
func TestUnknownRoutes(t *testing.T) {
	for _, tt := range []struct {
		method, path string
		status       int
		code         string
	}{
		{"GET", "/no-existe", http.StatusNotFound, "not_found"},
		{"PATCH", "/session", http.StatusMethodNotAllowed, "method_not_allowed"},
	} {
		res := httptest.NewRecorder()
		New(nil, nil, webOrigin).ServeHTTP(res, httptest.NewRequest(tt.method, tt.path, nil))
		var body struct {
			Status        int
			Code          string
			CorrelationID uuid.UUID `json:"correlation_id"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s %s: %s: %v", tt.method, tt.path, res.Body, err)
		}
		if res.Code != tt.status || body.Status != tt.status || body.Code != tt.code || body.CorrelationID == uuid.Nil ||
			res.Header().Get("Content-Type") != "application/json" || (tt.status == http.StatusMethodNotAllowed) != (res.Header().Get("Allow") != "") {
			t.Errorf("%s %s: %d %v %s", tt.method, tt.path, res.Code, res.Header(), res.Body)
		}
	}
}

// Las rutas que sí existen conservan sus parámetros.
func TestRouteParameters(t *testing.T) {
	res := httptest.NewRecorder()
	New(nil, nil, webOrigin).ServeHTTP(res, httptest.NewRequest("GET", "/schemas/ApiError.json", nil))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "correlation_id") {
		t.Errorf("%d %s", res.Code, res.Body)
	}
}

// El contrato dice qué rutas exigen sesión: todas menos las públicas.
func TestContractSecurity(t *testing.T) {
	res := httptest.NewRecorder()
	New(nil, nil, webOrigin).ServeHTTP(res, httptest.NewRequest("GET", "/openapi.json", nil))
	var contract struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Security    []map[string][]string
		}
	}
	if err := json.Unmarshal(res.Body.Bytes(), &contract); err != nil {
		t.Fatal(err)
	}
	var public, private []string
	for _, operations := range contract.Paths {
		for _, op := range operations {
			if len(op.Security) == 1 && op.Security[0]["session"] != nil {
				private = append(private, op.OperationID)
			} else {
				public = append(public, op.OperationID)
			}
		}
	}
	slices.Sort(public)
	if !slices.Equal(public, []string{"get-ready", "sign-in"}) || len(private) == 0 {
		t.Errorf("rutas públicas = %v, con sesión = %v", public, private)
	}
}

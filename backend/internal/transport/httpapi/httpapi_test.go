package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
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
			New(tt.db, web).ServeHTTP(res, req)

			if res.Code != tt.status {
				t.Errorf("estado = %d, se esperaba %d", res.Code, tt.status)
			}
			if got := res.Header().Get("Access-Control-Allow-Origin"); got != tt.allowOrigin {
				t.Errorf("Access-Control-Allow-Origin = %q, se esperaba %q", got, tt.allowOrigin)
			}
		})
	}
}

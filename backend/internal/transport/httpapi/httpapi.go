// Package httpapi expone los casos de uso por HTTP y publica el contrato OpenAPI con Huma.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

// Pinger comprueba que la base responde.
type Pinger interface {
	Ping(ctx context.Context) error
}

type readyOutput struct {
	Body struct {
		Status string `json:"status" enum:"ready"`
	}
}

// New construye las rutas. webOrigin es el único origen de navegador admitido.
func New(db Pinger, webOrigin string) http.Handler {
	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("Tecnomóvil API", "0.1.0"))

	huma.Get(api, "/ready", func(ctx context.Context, _ *struct{}) (*readyOutput, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			return nil, huma.Error503ServiceUnavailable("database_unavailable")
		}
		out := &readyOutput{}
		out.Body.Status = "ready"
		return out, nil
	})

	return cors(webOrigin, mux)
}

// cors permite a la web, publicada en otro dominio, llamar a la API.
func cors(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		if r.Header.Get("Origin") == origin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

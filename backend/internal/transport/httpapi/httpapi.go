// Package httpapi expone los casos de uso por HTTP y publica el contrato OpenAPI con Huma.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/correlation"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/products"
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
func New(db Pinger, svc *access.Service, productSvc *products.Service, webOrigin string) http.Handler {
	// Un sitio ajeno no puede usar la cookie de quien ya ingresó. El POS no es un navegador y pasa.
	csrf := http.NewCrossOriginProtection()
	if err := csrf.AddTrustedOrigin(webOrigin); err != nil {
		panic("WEB_ORIGIN: " + err.Error())
	}
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusInternalServerError, errCrossOrigin)
	}))

	mux := http.NewServeMux()
	config := huma.DefaultConfig("Tecnomóvil API", "0.1.0")
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		sessionCookie: {Type: "apiKey", In: "cookie", Name: sessionCookie},
		posToken:      {Type: "http", Scheme: "bearer"},
	}
	api := humago.New(mux, config)
	registerSession(api, svc, webOrigin)
	registerPOS(api, svc)
	registerBranches(api, svc)
	registerDevices(api, svc)
	registerEmployees(api, svc)
	registerRoles(api, svc)
	registerCatalog(api, svc, productSvc)

	huma.Get(api, "/ready", func(ctx context.Context, _ *struct{}) (*readyOutput, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			return nil, errDatabaseUnavailable
		}
		out := &readyOutput{}
		out.Body.Status = "ready"
		return out, nil
	})

	return correlate(cors(webOrigin, csrf.Handler(unmatched(mux))))
}

// correlate da a cada petición su identificador. El del cliente no se acepta: podría repetir uno ajeno.
func correlate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(correlation.Start(r.Context())))
	})
}

// cors permite a la web, publicada en otro dominio, llamar a la API.
func cors(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		if r.Header.Get("Origin") == origin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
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

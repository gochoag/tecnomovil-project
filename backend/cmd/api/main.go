// Command api atiende las peticiones HTTP de la web y del POS.
package main

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/bootstrap"
	"github.com/gochoag/tecnomovil-project/backend/internal/transport/httpapi"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/products"
)

func main() {
	bootstrap.Main(4, func(pool *pgxpool.Pool) http.Handler {
		return httpapi.New(pool, access.New(pool), products.New(pool), bootstrap.RequiredEnv("WEB_ORIGIN"))
	})
}

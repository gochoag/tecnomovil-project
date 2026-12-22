// Command api atiende las peticiones HTTP de la web y del POS.
package main

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/bootstrap"
	"github.com/gochoag/tecnomovil-project/backend/internal/transport/httpapi"
)

func main() {
	bootstrap.Main(4, func(pool *pgxpool.Pool) http.Handler {
		return httpapi.New(pool, bootstrap.RequiredEnv("WEB_ORIGIN"))
	})
}

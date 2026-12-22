// Command worker ejecuta los trabajos persistentes. Aún no hay cola: solo arranca, informa su salud y se detiene.
package main

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/bootstrap"
)

func main() {
	bootstrap.Main(2, func(*pgxpool.Pool) http.Handler { return http.NotFoundHandler() })
}

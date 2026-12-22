// Package bootstrap ensambla la configuración, el pool y el servidor HTTP que comparten la API y el trabajador.
package bootstrap

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Main ejecuta el proceso hasta recibir SIGINT o SIGTERM. Con -health solo consulta el /health del
// proceso en marcha: la imagen de producción no trae curl. maxConns es su parte del presupuesto de conexiones.
func Main(maxConns int32, handler func(*pgxpool.Pool) http.Handler) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	addr := cmp.Or(os.Getenv("HTTP_ADDR"), ":8000")

	var err error
	if slices.Contains(os.Args[1:], "-health") {
		err = checkHealth(addr)
	} else {
		err = run(addr, maxConns, handler)
	}
	if err != nil {
		slog.Error("proceso detenido", "error", err)
		os.Exit(1)
	}
}

// RequiredEnv devuelve la variable o termina el proceso si falta.
func RequiredEnv(name string) string {
	value := os.Getenv(name)
	if value == "" {
		slog.Error("falta una variable de entorno", "name", name)
		os.Exit(1)
	}
	return value
}

func run(addr string, maxConns int32, handler func(*pgxpool.Pool) http.Handler) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := pgxpool.ParseConfig(RequiredEnv("DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("DATABASE_URL: %w", err)
	}
	cfg.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	mux := http.NewServeMux()
	// Sin base de datos: si PostgreSQL cae, Docker no debe reiniciar el proceso en bucle.
	mux.HandleFunc("GET /health", func(http.ResponseWriter, *http.Request) {})
	mux.Handle("/", handler(pool))

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	slog.Info("escuchando", "addr", ln.Addr().String())

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	// El VPS concede 20 s antes de matar el contenedor.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func checkHealth(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 2 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("/health respondió %s", res.Status)
	}
	return nil
}

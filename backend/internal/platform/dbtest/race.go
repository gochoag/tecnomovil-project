package dbtest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Committed hace de pool para un caso de uso: confirma de verdad, sin escribir el historial, que el rol de la API no podría
// borrar al terminar la prueba. beforeCommit, si no es nulo, corre en lugar de la auditoría, el último paso de cada caso de
// uso, con sus filas todavía retenidas.
func Committed(pool *pgxpool.Pool, beforeCommit func(pid uint32)) pgx.Tx {
	return raceDB{pool: pool, beforeCommit: beforeCommit}
}

type raceDB struct {
	pgx.Tx       // nulo: solo se usan los métodos de abajo
	pool         *pgxpool.Pool
	beforeCommit func(pid uint32)
}

func (db raceDB) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := db.pool.Begin(ctx)
	return raceTx{tx, db.beforeCommit}, err
}

func (db raceDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	// Los rechazos se anotan fuera de la transacción.
	if isAudit(sql) {
		return pgconn.CommandTag{}, nil
	}
	return db.pool.Exec(ctx, sql, args...)
}

func (db raceDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return db.pool.Query(ctx, sql, args...)
}

func (db raceDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return db.pool.QueryRow(ctx, sql, args...)
}

type raceTx struct {
	pgx.Tx
	beforeCommit func(pid uint32)
}

func (tx raceTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if !isAudit(sql) {
		return tx.Tx.Exec(ctx, sql, args...)
	}
	if tx.beforeCommit != nil {
		tx.beforeCommit(tx.Conn().PgConn().PID())
	}
	// Sus claves foráneas retienen estas filas: sin esto, un interbloqueo con la auditoría no se vería.
	for i, table := range []string{"employees", "devices", "branches"} {
		if _, err := tx.Tx.Exec(ctx, "SELECT FROM "+table+" WHERE id = $1 FOR KEY SHARE", args[i]); err != nil {
			return pgconn.CommandTag{}, err
		}
	}
	return pgconn.CommandTag{}, nil
}

func isAudit(sql string) bool { return strings.Contains(sql, "INSERT INTO audit_log") }

// WaitBlocked espera a que otra conexión se quede esperando a la de pid.
func WaitBlocked(t *testing.T, pool *pgxpool.Pool, pid uint32) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var waiting bool
		if err := pool.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE $1::integer = ANY (pg_blocking_pids(pid)))", int32(pid)).Scan(&waiting); err != nil {
			t.Error(err)
			return
		}
		if waiting {
			return
		}
		if time.Now().After(deadline) {
			t.Error("la segunda operación no esperó a la primera")
			return
		}
	}
}

// Race ejecuta first y, justo antes de que confirme, lanza second y comprueba que se queda esperándolo.
func Race(t *testing.T, pool *pgxpool.Pool, first, second func(db pgx.Tx) error) (error, error) {
	t.Helper()
	done := make(chan error, 1)
	launched := false
	firstErr := first(Committed(pool, func(pid uint32) {
		launched = true
		go func() { done <- second(Committed(pool, nil)) }()
		WaitBlocked(t, pool, pid)
	}))
	if !launched {
		t.Fatalf("la primera operación no llegó a confirmar: %v", firstErr)
	}
	return firstErr, Result(t, done)
}

// Result espera a la segunda operación. Con límite: si se agota el de go test, no se borra lo creado.
func Result(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("la segunda operación no terminó")
		return nil
	}
}

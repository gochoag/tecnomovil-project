package dbtest

import (
	"context"
	"regexp"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// AsPool hace de pool sobre la transacción de la prueba. Falla si un caso de uso escribe sin abrir la suya o si, con ella
// abierta, usa algo que no va por ella: en producción iría por otra conexión.
func AsPool(t *testing.T, tx pgx.Tx) pgx.Tx { return poolTx{tx, t, new(bool)} }

type poolTx struct {
	pgx.Tx
	t    *testing.T
	busy *bool
}

func (p poolTx) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := p.Tx.Begin(ctx)
	*p.busy = true
	return openTx{tx, p.busy}, err
}

var (
	writeRe = regexp.MustCompile(`\b(INSERT|UPDATE|DELETE)\b`)
	// Contar un intento, darlo por bueno y anotar un rechazo no son parte de un cambio.
	looseWriteRe = regexp.MustCompile(`^-- name: (ReservePasswordAttempt|ReservePINAttempt|AcceptPassword|AcceptPIN|InsertEntry) `)
)

func (p poolTx) check(sql string) {
	if *p.busy {
		p.t.Errorf("fuera de la transacción del caso de uso: %s", sql)
	}
	if writeRe.MatchString(sql) && !looseWriteRe.MatchString(sql) {
		p.t.Errorf("escribe sin una transacción abierta: %s", sql)
	}
}

func (p poolTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	p.check(sql)
	if slices.Contains(args, any("succeeded")) {
		p.t.Errorf("anota que se hizo sin una transacción abierta: %s", sql)
	}
	return p.Tx.Exec(ctx, sql, args...)
}

func (p poolTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	p.check(sql)
	return p.Tx.Query(ctx, sql, args...)
}

func (p poolTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	p.check(sql)
	return p.Tx.QueryRow(ctx, sql, args...)
}

type openTx struct {
	pgx.Tx
	busy *bool
}

func (tx openTx) Commit(ctx context.Context) error {
	*tx.busy = false
	return tx.Tx.Commit(ctx)
}

func (tx openTx) Rollback(ctx context.Context) error {
	*tx.busy = false
	return tx.Tx.Rollback(ctx)
}

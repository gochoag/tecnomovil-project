package dbtest

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/correlation"
)

// ErrAudit es el fallo que provoca FailingAudit.
var ErrAudit = errors.New("fallo de prueba")

// FailingAudit falla al anotar la auditoría, el último paso de cada caso de uso.
type FailingAudit struct{ pgx.Tx }

func (tx FailingAudit) Begin(ctx context.Context) (pgx.Tx, error) {
	inner, err := tx.Tx.Begin(ctx)
	return FailingAudit{inner}, err
}

func (tx FailingAudit) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if isAudit(sql) {
		return pgconn.CommandTag{}, ErrAudit
	}
	return tx.Tx.Exec(ctx, sql, args...)
}

// History devuelve lo que anotó la petición de ctx, en orden: acción, resultado, motivo, persona, objeto, equipo, sucursal
// y datos nuevos.
func History(ctx context.Context, t *testing.T, tx pgx.Tx) []string {
	t.Helper()
	rows, err := tx.Query(t.Context(), `
		SELECT concat_ws(' ', a.action, a.outcome, a.reason, 'por=' || coalesce(a.employee_id::text, 'nadie'),
			a.entity_type || '=' || a.entity_public_id, 'equipo=' || d.code, 'en=' || b.name, a.changes)
		FROM audit_log a LEFT JOIN devices d ON d.id = a.device_id LEFT JOIN branches b ON b.id = a.branch_id
		WHERE a.correlation_id = $1 ORDER BY a.id`, correlation.ID(ctx))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

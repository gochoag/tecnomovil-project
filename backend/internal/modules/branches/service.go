// Package branches es el propietario de las sucursales.
package branches

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches/internal/store"
)

// Branch es una sucursal. ID relaciona módulos y nunca sale de la API.
type Branch struct {
	ID       int64
	PublicID uuid.UUID
	Name     string
	IsActive bool
}

// Service reúne las operaciones sobre sucursales.
type Service struct {
	queries *store.Queries
}

// New construye el servicio sobre el pool del proceso.
func New(pool *pgxpool.Pool) *Service {
	return &Service{queries: store.New(pool)}
}

// Bind devuelve el servicio dentro de la transacción del caso de uso.
func (s *Service) Bind(tx pgx.Tx) *Service {
	return &Service{queries: s.queries.WithTx(tx)}
}

// List devuelve todas las sucursales por nombre.
func (s *Service) List(ctx context.Context) ([]Branch, error) {
	rows, err := s.queries.ListBranches(ctx)
	if err != nil {
		return nil, err
	}
	branches := make([]Branch, len(rows))
	for i, row := range rows {
		branches[i] = Branch(row)
	}
	return branches, nil
}

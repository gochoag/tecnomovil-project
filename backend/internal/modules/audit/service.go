// Package audit es el propietario del historial de cambios y rechazos, que solo se agrega.
package audit

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit/internal/store"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/correlation"
)

// Entry es un hecho del historial. Nunca lleva claves, PIN ni credenciales.
type Entry struct {
	EmployeeID int64 // quien actúa; 0 si es un comando del servidor
	DeviceID   int64 // 0 en la web
	BranchID   int64
	Action     string // como session.create
	EntityType string
	EntityID   uuid.UUID
	Denied     bool
	Reason     string
	Changes    any // los datos nuevos, que se guardan en JSON
}

// Service agrega hechos al historial.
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

// Record agrega un hecho con el identificador de la petición.
func (s *Service) Record(ctx context.Context, e Entry) error {
	outcome := "succeeded"
	if e.Denied {
		outcome = "denied"
	}
	var changes []byte
	if e.Changes != nil {
		var err error
		if changes, err = json.Marshal(e.Changes); err != nil {
			return err
		}
	}
	return s.queries.InsertEntry(ctx, store.InsertEntryParams{
		EmployeeID:     optional(e.EmployeeID),
		DeviceID:       optional(e.DeviceID),
		BranchID:       optional(e.BranchID),
		Action:         e.Action,
		EntityType:     e.EntityType,
		EntityPublicID: optional(e.EntityID),
		Outcome:        outcome,
		Reason:         optional(e.Reason),
		Changes:        changes,
		CorrelationID:  optional(correlation.ID(ctx)),
	})
}

// optional guarda el valor vacío como nulo.
func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

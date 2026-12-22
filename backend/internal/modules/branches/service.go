// Package branches es el propietario de las sucursales y de sus equipos.
package branches

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches/internal/store"
)

var (
	ErrNotFound    = errors.New("no hay una sucursal o un equipo con ese identificador")
	ErrInvalidName = errors.New("el nombre debe tener entre 1 y 60 caracteres")
	ErrNameTaken   = errors.New("otra sucursal ya tiene ese nombre")
)

// Branch es una sucursal. ID relaciona módulos y nunca sale de la API.
type Branch struct {
	ID       int64
	PublicID uuid.UUID
	Name     string
	IsActive bool
}

// Service reúne las operaciones sobre sucursales y equipos.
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

// Find devuelve una sucursal por su identificador público.
func (s *Service) Find(ctx context.Context, id uuid.UUID) (Branch, error) {
	row, err := s.queries.FindBranch(ctx, id)
	return Branch(row), found(err)
}

// Create abre una sucursal con sus zonas de venta y de inspección.
func (s *Service) Create(ctx context.Context, name string) (Branch, error) {
	name, err := NormalizeName(name)
	if err != nil {
		return Branch{}, err
	}
	row, err := s.queries.InsertBranch(ctx, name)
	return Branch(row), taken(err)
}

// Change son los datos que cambian de una sucursal. Lo nulo queda igual.
type Change struct {
	Name     *string `json:"name,omitempty"`
	IsActive *bool   `json:"is_active,omitempty"`
}

// Update cambia una sucursal.
func (s *Service) Update(ctx context.Context, id int64, c Change) (Branch, error) {
	if c.Name != nil {
		name, err := NormalizeName(*c.Name)
		if err != nil {
			return Branch{}, err
		}
		c.Name = &name
	}
	row, err := s.queries.UpdateBranch(ctx, store.UpdateBranchParams{ID: id, Name: c.Name, IsActive: c.IsActive})
	return Branch(row), taken(err)
}

// NormalizeName quita los espacios sobrantes del nombre de una sucursal o de un equipo y lo valida.
func NormalizeName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if n := utf8.RuneCountInString(name); n == 0 || n > 60 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrInvalidName
	}
	return name, nil
}

func found(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func taken(err error) error {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.ConstraintName == "branches_name_uidx" {
		return ErrNameTaken
	}
	return err
}

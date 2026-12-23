// Package identity es el propietario de las personas, sus puestos y sus sesiones.
package identity

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity/internal/store"
	"github.com/gochoag/tecnomovil-project/backend/internal/shared/text"
)

var (
	ErrInvalidName      = errors.New("el nombre debe tener entre 1 y 120 caracteres")
	ErrInvalidUsername  = errors.New("el usuario debe tener entre 3 y 40 caracteres: letras sin tilde, números, punto, guion o guion bajo")
	ErrInvalidEmail     = errors.New("el correo no es válido")
	ErrUsernameTaken    = errors.New("ese usuario ya existe")
	ErrEmailTaken       = errors.New("ese correo ya lo usa otra persona")
	ErrEmployeeNotFound = errors.New("no hay una persona activa con ese usuario")
	ErrNotFound         = errors.New("no hay una persona, un puesto o una sesión con ese identificador")
)

// La misma regla que employees_username_check.
var usernameRe = regexp.MustCompile(`^[a-z0-9._-]{3,40}$`)

// Service reúne las operaciones sobre personas y sesiones.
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

// Person es quien actúa. EmployeeID relaciona módulos y nunca sale de la API.
type Person struct {
	EmployeeID       int64
	EmployeePublicID uuid.UUID
	IsOwner          bool
}

// Profile son los datos de una persona. Email es opcional.
type Profile struct {
	FullName string `json:"full_name"`
	Username string `json:"username"`
	Email    string `json:"email,omitempty"`
}

// Normalize quita espacios sobrantes, pasa el usuario a minúsculas y valida los datos.
func (p Profile) Normalize() (Profile, error) {
	var ok bool
	if p.FullName, ok = text.Line(p.FullName, 120); !ok {
		return p, ErrInvalidName
	}
	p.Username = normalizeUsername(p.Username)
	if !usernameRe.MatchString(p.Username) {
		return p, ErrInvalidUsername
	}
	p.Email = strings.TrimSpace(p.Email)
	if p.Email != "" {
		if address, err := mail.ParseAddress(p.Email); err != nil || address.Address != p.Email || len(p.Email) > 254 {
			return p, ErrInvalidEmail
		}
	}
	return p, nil
}

func normalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// Assignment es el puesto de una persona en una sucursal, con los permisos que le da.
type Assignment struct {
	BranchID    int64
	RoleName    string
	Permissions []string
}

// Assignments devuelve las sucursales donde trabaja una persona.
func (s *Service) Assignments(ctx context.Context, employeeID int64) ([]Assignment, error) {
	rows, err := s.queries.ListAssignments(ctx, employeeID)
	if err != nil {
		return nil, err
	}
	assignments := make([]Assignment, len(rows))
	for i, row := range rows {
		assignments[i] = Assignment(row)
	}
	return assignments, nil
}

// Permissions devuelve todos los permisos que existen.
func (s *Service) Permissions(ctx context.Context) ([]string, error) {
	return s.queries.ListPermissions(ctx)
}

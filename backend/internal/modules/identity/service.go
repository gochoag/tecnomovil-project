// Package identity es el propietario de las personas, sus puestos y sus sesiones.
package identity

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity/internal/store"
)

var (
	ErrInvalidName      = errors.New("el nombre debe tener entre 1 y 120 caracteres")
	ErrInvalidUsername  = errors.New("el usuario debe tener entre 3 y 40 caracteres: letras sin tilde, números, punto, guion o guion bajo")
	ErrInvalidEmail     = errors.New("el correo no es válido")
	ErrUsernameTaken    = errors.New("ese usuario ya existe")
	ErrEmailTaken       = errors.New("ese correo ya lo usa otra persona")
	ErrEmployeeNotFound = errors.New("no hay una persona activa con ese usuario")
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

// Owner son los datos de una dueña o un dueño. Email es opcional.
type Owner struct {
	FullName, Username, Email string
}

// Normalize quita espacios sobrantes, pasa el usuario a minúsculas y valida los datos.
func (o Owner) Normalize() (Owner, error) {
	o.FullName = strings.Join(strings.Fields(o.FullName), " ")
	o.Username = normalizeUsername(o.Username)
	o.Email = strings.TrimSpace(o.Email)
	if n := utf8.RuneCountInString(o.FullName); n == 0 || n > 120 {
		return o, ErrInvalidName
	}
	if !usernameRe.MatchString(o.Username) {
		return o, ErrInvalidUsername
	}
	if o.Email != "" {
		if address, err := mail.ParseAddress(o.Email); err != nil || address.Address != o.Email {
			return o, ErrInvalidEmail
		}
	}
	return o, nil
}

func normalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// CreateOwner registra a una dueña o un dueño y devuelve su identificador público.
func (s *Service) CreateOwner(ctx context.Context, o Owner, password Hash) (uuid.UUID, error) {
	o, err := o.Normalize()
	if err != nil {
		return uuid.Nil, err
	}
	var email *string
	if o.Email != "" {
		email = &o.Email
	}
	row, err := s.queries.InsertOwner(ctx, store.InsertOwnerParams{
		FullName: o.FullName, Username: o.Username, Email: email, PasswordHash: string(password),
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case "employees_username_key":
			return uuid.Nil, ErrUsernameTaken
		case "employees_email_uidx":
			return uuid.Nil, ErrEmailTaken
		}
	}
	return row.PublicID, err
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

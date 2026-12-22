package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity/internal/store"
)

// La tienda la quiso fija: dura lo mismo aunque no se use.
const webSessionDays = 7

// ErrNoSession indica que la sesión no existe, venció, se cerró o es de una persona dada de baja.
var ErrNoSession = errors.New("no hay una sesión abierta")

// Session es una sesión vigente y su persona.
type Session struct {
	ID                 int64
	PublicID           uuid.UUID
	EmployeeID         int64
	EmployeePublicID   uuid.UUID
	FullName           string
	Username           string
	IsOwner            bool
	HasPIN             bool
	MustChangePassword bool
}

// OpenedSession es una sesión recién abierta. Token solo existe aquí: la base guarda su huella.
type OpenedSession struct {
	PublicID  uuid.UUID
	Token     string
	ExpiresAt time.Time
}

// OpenWebSession abre una sesión en la web para quien ya comprobó su clave.
func (s *Service) OpenWebSession(ctx context.Context, a Attempt) (OpenedSession, error) {
	if err := accepted(s.queries.AcceptPassword(ctx, store.AcceptPasswordParams{
		ID: a.EmployeeID, PasswordHash: string(a.accepted),
	})); err != nil {
		return OpenedSession{}, err
	}
	token := rand.Text()
	row, err := s.queries.InsertWebSession(ctx, store.InsertWebSessionParams{
		TokenHash: tokenHash(token), EmployeeID: a.EmployeeID, ValidDays: webSessionDays,
	})
	return OpenedSession{PublicID: row.PublicID, Token: token, ExpiresAt: row.ExpiresAt.Time}, err
}

// WebSession devuelve la sesión web vigente de un token.
func (s *Service) WebSession(ctx context.Context, token string) (Session, error) {
	row, err := s.queries.FindWebSession(ctx, tokenHash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, err
	}
	return Session{
		ID: row.ID, PublicID: row.PublicID, EmployeeID: row.EmployeeID, EmployeePublicID: row.EmployeePublicID,
		FullName: row.FullName, Username: row.Username, IsOwner: row.IsOwner, HasPIN: row.HasPin,
		MustChangePassword: row.MustChangePassword,
	}, nil
}

// CloseSession cierra una sesión.
func (s *Service) CloseSession(ctx context.Context, id int64) error {
	rows, err := s.queries.RevokeSession(ctx, id)
	if err == nil && rows == 0 {
		return ErrNoSession
	}
	return err
}

// El token tiene 130 bits al azar: basta SHA-256, sin el coste de la huella de una clave.
func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

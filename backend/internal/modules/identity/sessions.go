package identity

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity/internal/store"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/token"
)

// La tienda las quiso fijas: duran lo mismo aunque no se usen.
const (
	webSessionHours    = 7 * 24
	deviceSessionHours = 12
)

// ErrNoSession indica que la sesión no existe, venció, se cerró o es de una persona dada de baja.
var ErrNoSession = errors.New("no hay una sesión abierta")

// Session es una sesión vigente y su persona.
type Session struct {
	Person
	ID                 int64
	PublicID           uuid.UUID
	DeviceID           int64 // 0 en la web
	FullName           string
	Username           string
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
	return s.openSession(ctx, a, nil, webSessionHours)
}

// OpenDeviceSession abre una sesión en un equipo para quien ya comprobó su clave. Reemplaza la que tenía ahí.
func (s *Service) OpenDeviceSession(ctx context.Context, a Attempt, deviceID int64) (OpenedSession, error) {
	return s.openSession(ctx, a, &deviceID, deviceSessionHours)
}

func (s *Service) openSession(ctx context.Context, a Attempt, deviceID *int64, hours int32) (OpenedSession, error) {
	// Retiene la fila de la persona: dos ingresos a la vez en un equipo no dejan dos sesiones.
	if err := s.AcceptPassword(ctx, a); err != nil {
		return OpenedSession{}, err
	}
	if deviceID != nil {
		if err := s.queries.RevokeDeviceSessions(ctx, store.RevokeDeviceSessionsParams{DeviceID: *deviceID, EmployeeID: &a.EmployeeID}); err != nil {
			return OpenedSession{}, err
		}
	}
	secret, hash := token.New()
	row, err := s.queries.InsertSession(ctx, store.InsertSessionParams{
		TokenHash: hash, EmployeeID: a.EmployeeID, DeviceID: deviceID, ValidHours: hours,
	})
	return OpenedSession{PublicID: row.PublicID, Token: secret, ExpiresAt: row.ExpiresAt.Time}, err
}

// ResumeSession devuelve su sesión del equipo a quien comprobó su PIN, con otro token: el anterior deja de servir.
func (s *Service) ResumeSession(ctx context.Context, a PINAttempt) (OpenedSession, error) {
	if err := s.AcceptPIN(ctx, a); err != nil {
		return OpenedSession{}, err
	}
	secret, hash := token.New()
	row, err := s.queries.ResumeSession(ctx, store.ResumeSessionParams{ID: a.sessionID, TokenHash: hash})
	if errors.Is(err, pgx.ErrNoRows) {
		return OpenedSession{}, ErrPasswordRequired
	}
	return OpenedSession{PublicID: row.PublicID, Token: secret, ExpiresAt: row.ExpiresAt.Time}, err
}

// WebSession devuelve la sesión web vigente de un token.
func (s *Service) WebSession(ctx context.Context, secret string) (Session, error) {
	return s.findSession(ctx, secret, false)
}

// DeviceSession devuelve la sesión vigente en un equipo de un token. No comprueba el equipo.
func (s *Service) DeviceSession(ctx context.Context, secret string) (Session, error) {
	return s.findSession(ctx, secret, true)
}

func (s *Service) findSession(ctx context.Context, secret string, onDevice bool) (Session, error) {
	row, err := s.queries.FindSession(ctx, store.FindSessionParams{TokenHash: token.Hash(secret), OnDevice: onDevice})
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, err
	}
	session := Session{
		Person: Person{EmployeeID: row.EmployeeID, EmployeePublicID: row.EmployeePublicID, IsOwner: row.IsOwner},
		ID:     row.ID, PublicID: row.PublicID, FullName: row.FullName, Username: row.Username, HasPIN: row.HasPin,
		MustChangePassword: row.MustChangePassword,
	}
	if row.DeviceID != nil {
		session.DeviceID = *row.DeviceID
	}
	return session, nil
}

// CloseSession cierra una sesión.
func (s *Service) CloseSession(ctx context.Context, id int64) error {
	rows, err := s.queries.RevokeSession(ctx, id)
	if err == nil && rows == 0 {
		return ErrNoSession
	}
	return err
}

// CloseDeviceSessions cierra todas las sesiones de un equipo.
func (s *Service) CloseDeviceSessions(ctx context.Context, deviceID int64) error {
	return s.queries.RevokeDeviceSessions(ctx, store.RevokeDeviceSessionsParams{DeviceID: deviceID})
}

// ActiveSession es una sesión abierta de una persona, sin su token.
type ActiveSession struct {
	PublicID  uuid.UUID
	DeviceID  int64 // 0 en la web
	CreatedAt time.Time
	ExpiresAt time.Time
}

// ActiveSessions devuelve las sesiones abiertas de una persona, de la más nueva a la más antigua.
func (s *Service) ActiveSessions(ctx context.Context, employeeID uuid.UUID) ([]ActiveSession, error) {
	id, err := s.queries.FindEmployeeID(ctx, employeeID)
	if err != nil {
		return nil, found(err)
	}
	rows, err := s.queries.ListSessions(ctx, id)
	if err != nil {
		return nil, err
	}
	sessions := make([]ActiveSession, len(rows))
	for i, row := range rows {
		sessions[i] = ActiveSession{PublicID: row.PublicID, CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time}
		if row.DeviceID != nil {
			sessions[i].DeviceID = *row.DeviceID
		}
	}
	return sessions, nil
}

// CloseEmployeeSession cierra una sesión de una persona ya retenida con LockEmployee.
func (s *Service) CloseEmployeeSession(ctx context.Context, e Employee, id uuid.UUID) error {
	rows, err := s.queries.RevokeEmployeeSession(ctx, store.RevokeEmployeeSessionParams{PublicID: id, EmployeeID: e.EmployeeID})
	if err == nil && rows == 0 {
		return ErrNotFound
	}
	return err
}

// CloseEmployeeSessions cierra las sesiones de una persona ya retenida con LockEmployee, menos keptID.
func (s *Service) CloseEmployeeSessions(ctx context.Context, e Employee, keptID int64) error {
	return s.queries.RevokeSessionsExcept(ctx, store.RevokeSessionsExceptParams{EmployeeID: e.EmployeeID, KeptID: keptID})
}

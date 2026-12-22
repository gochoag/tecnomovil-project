// Package access coordina el ingreso y las credenciales: identidad y auditoría en una sola transacción.
package access

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

var (
	// ErrInvalidCredentials no dice si falló el usuario o la clave, ni si está bloqueado.
	ErrInvalidCredentials = errors.New("el usuario o la clave no son correctos")
	ErrSamePassword       = errors.New("la clave nueva es igual a la actual")
)

// DB abre la transacción de cada caso de uso.
type DB interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Service reúne los casos de uso de acceso.
type Service struct {
	db       DB
	identity *identity.Service
	branches *branches.Service
	audit    *audit.Service
}

// New construye los casos de uso sobre el pool del proceso.
func New(pool *pgxpool.Pool) *Service {
	return &Service{db: pool, identity: identity.New(pool), branches: branches.New(pool), audit: audit.New(pool)}
}

// Bind devuelve los casos de uso dentro de tx: cada uno confirma en un punto de guardado.
func (s *Service) Bind(tx pgx.Tx) *Service {
	return &Service{db: tx, identity: s.identity.Bind(tx), branches: s.branches.Bind(tx), audit: s.audit.Bind(tx)}
}

// within ejecuta fn con los servicios en una transacción: confirma todo o nada.
func (s *Service) within(ctx context.Context, fn func(*Service) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return fn(s.Bind(tx)) })
}

// SignIn abre una sesión web.
func (s *Service) SignIn(ctx context.Context, username, password string) (identity.OpenedSession, error) {
	var opened identity.OpenedSession
	attempt, err := s.checkPassword(ctx, "session.create", username, password)
	if err == nil {
		err = s.within(ctx, func(s *Service) (err error) {
			if opened, err = s.identity.OpenWebSession(ctx, attempt); err != nil {
				return err
			}
			return s.audit.Record(ctx, audit.Entry{
				EmployeeID: attempt.EmployeeID, Action: "session.create", EntityType: "session", EntityID: opened.PublicID,
			})
		})
	}
	if errors.Is(err, identity.ErrWrongPassword) || errors.Is(err, identity.ErrNoAttempts) {
		err = ErrInvalidCredentials
	}
	return opened, err
}

// checkPassword comprueba la clave y anota el rechazo. Solo el de una persona que existe y con intentos:
// el bloqueo limita cuántas filas puede provocar quien prueba claves desde fuera.
func (s *Service) checkPassword(ctx context.Context, action, username, password string) (identity.Attempt, error) {
	attempt, err := s.identity.CheckPassword(ctx, username, password)
	if errors.Is(err, identity.ErrWrongPassword) {
		if auditErr := s.audit.Record(ctx, audit.Entry{
			EmployeeID: attempt.EmployeeID, Action: action, EntityType: "employee", EntityID: attempt.EmployeePublicID,
			Denied: true, Reason: "wrong_password",
		}); auditErr != nil {
			return attempt, auditErr
		}
	}
	return attempt, err
}

// Session devuelve la sesión web vigente de un token.
func (s *Service) Session(ctx context.Context, token string) (identity.Session, error) {
	return s.identity.WebSession(ctx, token)
}

// SignOut cierra la sesión.
func (s *Service) SignOut(ctx context.Context, session identity.Session) error {
	return s.within(ctx, func(s *Service) error {
		if err := s.identity.CloseSession(ctx, session.ID); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			EmployeeID: session.EmployeeID, Action: "session.revoke", EntityType: "session", EntityID: session.PublicID,
		})
	})
}

// ChangePassword cambia la clave propia y cierra las demás sesiones.
func (s *Service) ChangePassword(ctx context.Context, session identity.Session, current, next string) error {
	if next == current {
		return ErrSamePassword
	}
	// La huella se calcula fuera de la transacción: tarda y no debe retener una conexión.
	hash, err := identity.HashPassword(ctx, next)
	if err != nil {
		return err
	}
	return s.changeCredential(ctx, session, "password.change", current, func(s *Service, a identity.Attempt) error {
		return s.identity.ChangePassword(ctx, a, session, hash)
	})
}

// ChangePIN cambia el PIN propio. Pide la clave: con el PIN se vende a nombre de esa persona.
func (s *Service) ChangePIN(ctx context.Context, session identity.Session, password, pin string) error {
	hash, err := identity.HashPIN(ctx, pin)
	if err != nil {
		return err
	}
	return s.changeCredential(ctx, session, "pin.change", password, func(s *Service, a identity.Attempt) error {
		return s.identity.ChangePIN(ctx, a, hash)
	})
}

func (s *Service) changeCredential(ctx context.Context, session identity.Session, action, password string, change func(*Service, identity.Attempt) error) error {
	attempt, err := s.checkPassword(ctx, action, session.Username, password)
	if err != nil {
		return err
	}
	return s.within(ctx, func(s *Service) error {
		if err := change(s, attempt); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			EmployeeID: session.EmployeeID, Action: action, EntityType: "employee", EntityID: session.EmployeePublicID,
		})
	})
}

// Branch es una sucursal donde trabaja la persona. Role está vacío para la dueña o el dueño, que puede todo.
type Branch struct {
	PublicID uuid.UUID
	Name     string
	Role     string
}

// Branches devuelve las sucursales activas que alcanza la sesión.
func (s *Service) Branches(ctx context.Context, session identity.Session) ([]Branch, error) {
	assignments, err := s.identity.Assignments(ctx, session.EmployeeID)
	if err != nil {
		return nil, err
	}
	roles := make(map[int64]string, len(assignments))
	for _, a := range assignments {
		roles[a.BranchID] = a.RoleName
	}
	all, err := s.branches.List(ctx)
	if err != nil {
		return nil, err
	}
	reachable := []Branch{}
	for _, b := range all {
		role, assigned := roles[b.ID]
		if session.IsOwner {
			role = ""
		}
		if b.IsActive && (assigned || session.IsOwner) {
			reachable = append(reachable, Branch{PublicID: b.PublicID, Name: b.Name, Role: role})
		}
	}
	return reachable, nil
}

// CreateOwner registra a una dueña o un dueño desde el servidor.
func (s *Service) CreateOwner(ctx context.Context, owner identity.Owner, password string) error {
	hash, err := identity.HashPassword(ctx, password)
	if err != nil {
		return err
	}
	return s.within(ctx, func(s *Service) error {
		id, err := s.identity.CreateOwner(ctx, owner, hash)
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{Action: "employee.create", EntityType: "employee", EntityID: id, Reason: "server_command"})
	})
}

// ResetPassword pone una clave temporal desde el servidor y la devuelve.
func (s *Service) ResetPassword(ctx context.Context, username string) (string, error) {
	password, hash, err := identity.NewTemporaryPassword(ctx)
	if err != nil {
		return "", err
	}
	err = s.within(ctx, func(s *Service) error {
		id, err := s.identity.SetTemporaryPassword(ctx, username, hash)
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{Action: "password.reset", EntityType: "employee", EntityID: id, Reason: "server_command"})
	})
	return password, err
}

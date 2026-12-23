// Package access coordina el ingreso, las credenciales, las personas, los puestos, las sucursales y los equipos: cada
// cambio y su auditoría van en una sola transacción.
package access

import (
	"context"
	"errors"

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

// change ejecuta un cambio y lo anota en la misma transacción. fn completa la entrada con lo que cambió.
func (s *Service) change(ctx context.Context, entry audit.Entry, fn func(*Service, *audit.Entry) error) error {
	err := s.within(ctx, func(s *Service) error {
		if err := fn(s, &entry); err != nil {
			return err
		}
		return s.audit.Record(ctx, entry)
	})
	if errors.Is(err, ErrForbidden) {
		// Ya fuera de la transacción, que se revirtió.
		return s.deny(ctx, entry, "forbidden", err)
	}
	return err
}

// Change ejecuta un cambio de otro caso de uso que no es de ninguna sucursal: comprueba el permiso de la persona, y fn y su
// auditoría van en la misma transacción.
func (s *Service) Change(ctx context.Context, session identity.Session, permission string, entry audit.Entry, fn func(pgx.Tx, *audit.Entry) error) error {
	entry.EmployeeID, entry.DeviceID = session.EmployeeID, session.DeviceID
	return s.change(ctx, entry, func(s *Service, e *audit.Entry) error {
		reachable, err := s.Branches(ctx, session.Person)
		if err != nil {
			return err
		}
		if err := authorize(session.Person, reachable, permission, anyBranch); err != nil {
			return err
		}
		return fn(s.db.(pgx.Tx), e) // within la acaba de abrir
	})
}

// deny anota un rechazo y devuelve su causa.
func (s *Service) deny(ctx context.Context, entry audit.Entry, reason string, cause error) error {
	entry.Denied, entry.Reason = true, reason
	if err := s.audit.Record(ctx, entry); err != nil {
		return err
	}
	return cause
}

// about pone como autor y objeto de la entrada a una persona.
func about(p identity.Person, entry audit.Entry) audit.Entry {
	entry.EmployeeID, entry.EntityType, entry.EntityID = p.EmployeeID, "employee", p.EmployeePublicID
	return entry
}

// SignIn abre una sesión web.
func (s *Service) SignIn(ctx context.Context, username, password string) (identity.OpenedSession, error) {
	var opened identity.OpenedSession
	err := s.withPassword(ctx, audit.Entry{Action: "session.create"}, username, password,
		func(s *Service, a identity.Attempt, e *audit.Entry) (err error) {
			opened, err = s.identity.OpenWebSession(ctx, a)
			e.EntityType, e.EntityID = "session", opened.PublicID
			return err
		})
	return opened, err
}

// withPassword ejecuta un cambio que pide usuario y clave en lugar de una sesión.
func (s *Service) withPassword(ctx context.Context, entry audit.Entry, username, password string, fn func(*Service, identity.Attempt, *audit.Entry) error) error {
	attempt, err := s.checkPassword(ctx, entry, username, password)
	if err == nil {
		err = s.change(ctx, about(attempt.Person, entry), func(s *Service, e *audit.Entry) error { return fn(s, attempt, e) })
	}
	if errors.Is(err, ErrForbidden) || errors.Is(err, identity.ErrTemporaryPassword) {
		// La clave era correcta: equivocarse de sucursal no gasta intentos.
		if acceptErr := s.identity.AcceptPassword(ctx, attempt); acceptErr != nil {
			err = acceptErr
		}
	}
	if errors.Is(err, identity.ErrWrongPassword) || errors.Is(err, identity.ErrNoAttempts) {
		err = ErrInvalidCredentials
	}
	return err
}

// checkPassword comprueba la clave y anota el rechazo. Solo el de una persona que existe y con intentos:
// el bloqueo limita cuántas filas puede provocar quien prueba claves desde fuera.
func (s *Service) checkPassword(ctx context.Context, entry audit.Entry, username, password string) (identity.Attempt, error) {
	attempt, err := s.identity.CheckPassword(ctx, username, password)
	if errors.Is(err, identity.ErrWrongPassword) {
		err = s.deny(ctx, about(attempt.Person, entry), "wrong_password", err)
	}
	return attempt, err
}

// Session devuelve la sesión web vigente de un token.
func (s *Service) Session(ctx context.Context, token string) (identity.Session, error) {
	return s.identity.WebSession(ctx, token)
}

// SignOut cierra la sesión.
func (s *Service) SignOut(ctx context.Context, session identity.Session) error {
	return s.change(ctx, audit.Entry{
		EmployeeID: session.EmployeeID, DeviceID: session.DeviceID, Action: "session.revoke", EntityType: "session", EntityID: session.PublicID,
	}, func(s *Service, _ *audit.Entry) error { return s.identity.CloseSession(ctx, session.ID) })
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
	entry := audit.Entry{DeviceID: session.DeviceID, Action: action}
	attempt, err := s.checkPassword(ctx, entry, session.Username, password)
	if err != nil {
		return err
	}
	return s.change(ctx, about(session.Person, entry), func(s *Service, _ *audit.Entry) error { return change(s, attempt) })
}

// CreateOwner registra a una dueña o un dueño desde el servidor.
func (s *Service) CreateOwner(ctx context.Context, owner identity.Profile, password string) error {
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

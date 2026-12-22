package access

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

// EnrollDevice deja en espera un equipo nuevo y devuelve su credencial. La sucursal es provisional: la elige quien lo autoriza.
func (s *Service) EnrollDevice(ctx context.Context, username, password, name, platform string) (string, error) {
	// Antes de la clave: un nombre que no sirve no gasta un intento.
	if _, err := branches.NormalizeName(name); err != nil {
		return "", err
	}
	var credential string
	err := s.withPassword(ctx, audit.Entry{Action: "device.create"}, username, password,
		func(s *Service, a identity.Attempt, e *audit.Entry) error {
			if a.MustChangePassword {
				return identity.ErrTemporaryPassword
			}
			if err := s.identity.AcceptPassword(ctx, a); err != nil {
				return err
			}
			reachable, err := s.Branches(ctx, a.Person)
			if err != nil {
				return err
			}
			if len(reachable) == 0 {
				return ErrForbidden
			}
			e.EntityType, e.BranchID = "device", reachable[0].id
			e.EntityID, credential, err = s.branches.EnrollDevice(ctx, reachable[0].id, name, platform)
			return err
		})
	return credential, err
}

// SignInPOS abre la sesión de una persona en un equipo autorizado de una sucursal donde trabaja.
func (s *Service) SignInPOS(ctx context.Context, credential, username, password string) (identity.OpenedSession, error) {
	var opened identity.OpenedSession
	device, err := s.branches.AuthorizedDevice(ctx, credential)
	if err != nil {
		return opened, err
	}
	err = s.withPassword(ctx, on(device, "session.create"), username, password,
		func(s *Service, a identity.Attempt, e *audit.Entry) error {
			err := s.useDevice(ctx, a.Person, e)
			if err != nil {
				return err
			}
			opened, err = s.identity.OpenDeviceSession(ctx, a, device.ID)
			e.EntityType, e.EntityID = "session", opened.PublicID
			return err
		})
	return opened, err
}

// SwitchPerson cambia de persona con el PIN de quien ya ingresó con su clave en el equipo hace menos de 12 horas.
func (s *Service) SwitchPerson(ctx context.Context, credential, username, pin string) (identity.OpenedSession, error) {
	var opened identity.OpenedSession
	device, err := s.branches.AuthorizedDevice(ctx, credential)
	if err != nil {
		return opened, err
	}
	entry := on(device, "session.resume")
	attempt, err := s.identity.CheckPIN(ctx, device.ID, username, pin)
	entry = about(attempt.Person, entry)
	if errors.Is(err, identity.ErrWrongPIN) {
		err = s.deny(ctx, entry, "wrong_pin", err)
	}
	if err == nil {
		err = s.change(ctx, entry, func(s *Service, e *audit.Entry) error {
			err := s.useDevice(ctx, attempt.Person, e)
			if err != nil {
				return err
			}
			opened, err = s.identity.ResumeSession(ctx, attempt)
			e.EntityType, e.EntityID = "session", opened.PublicID
			return err
		})
	}
	if errors.Is(err, ErrForbidden) {
		// El PIN era correcto, como la clave en withPassword.
		if acceptErr := s.identity.AcceptPIN(ctx, attempt); acceptErr != nil {
			err = acceptErr
		}
	}
	if errors.Is(err, identity.ErrWrongPIN) || errors.Is(err, identity.ErrNoAttempts) {
		err = ErrInvalidCredentials
	}
	return opened, err
}

// on es la entrada de auditoría de un ingreso en un equipo.
func on(d branches.Device, action string) audit.Entry {
	return audit.Entry{DeviceID: d.ID, BranchID: d.BranchID, Action: action}
}

// useDevice retiene el equipo hasta el fin de la transacción, para que quien lo bloquee a la vez cierre también la
// sesión que se está abriendo, y comprueba que la persona trabaja en su sucursal.
func (s *Service) useDevice(ctx context.Context, person identity.Person, e *audit.Entry) error {
	branchID, err := s.branches.UseDevice(ctx, e.DeviceID)
	if err != nil {
		return err
	}
	e.BranchID = branchID
	reachable, err := s.Branches(ctx, person)
	if err == nil && !worksAt(reachable, branchID) {
		return ErrForbidden
	}
	return err
}

// POSSession devuelve la sesión vigente en un equipo de un token. Deja de servir si el equipo se bloquea,
// su sucursal se desactiva o la persona ya no trabaja ahí.
func (s *Service) POSSession(ctx context.Context, token string) (identity.Session, error) {
	session, err := s.identity.DeviceSession(ctx, token)
	if err != nil {
		return identity.Session{}, err
	}
	device, err := s.branches.Device(ctx, session.DeviceID)
	if err != nil {
		return identity.Session{}, err
	}
	reachable, err := s.Branches(ctx, session.Person)
	if err != nil {
		return identity.Session{}, err
	}
	if device.Status != branches.DeviceActive || !worksAt(reachable, device.BranchID) {
		return identity.Session{}, identity.ErrNoSession
	}
	return session, nil
}

// SessionDevice devuelve el equipo de una sesión del POS.
func (s *Service) SessionDevice(ctx context.Context, session identity.Session) (Device, error) {
	device, err := s.branches.Device(ctx, session.DeviceID)
	if err != nil {
		return Device{}, err
	}
	list, err := s.withBranch(ctx, device)
	if err != nil {
		return Device{}, err
	}
	return list[0], nil
}

// MoveOwnDevice cambia de sucursal el celular donde está la persona, entre dos donde trabaja.
// Una PC se mueve solo desde la web: aquí bastaría el PIN de la dueña.
func (s *Service) MoveOwnDevice(ctx context.Context, session identity.Session, branchID uuid.UUID) error {
	return s.change(ctx, by(session, moveDevice, "device"), func(s *Service, e *audit.Entry) error {
		device, err := s.branches.Device(ctx, session.DeviceID)
		if err != nil {
			return err
		}
		if device, err = s.branches.LockDevice(ctx, device.PublicID); err != nil {
			return err
		}
		e.EntityID, e.BranchID = device.PublicID, device.BranchID
		reachable, err := s.Branches(ctx, session.Person)
		if err != nil {
			return err
		}
		if !worksAt(reachable, device.BranchID) {
			return ErrOutOfReach
		}
		if device.Platform != branches.Android {
			return ErrForbidden
		}
		return s.moveTo(ctx, e, device, reachable, branchID)
	})
}

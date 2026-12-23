package access

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

// Device es un equipo con el identificador público de su sucursal.
type Device struct {
	branches.Device
	BranchPublicID uuid.UUID
}

// Devices devuelve los equipos de las sucursales donde la persona puede bloquearlos.
func (s *Service) Devices(ctx context.Context, session identity.Session) ([]Device, error) {
	reachable, err := s.Branches(ctx, session.Person)
	if err != nil {
		return nil, err
	}
	allowed := func(branchID int64) bool {
		return authorize(session.Person, reachable, revokeDevice, branchID) == nil
	}
	if !session.IsOwner && !slices.ContainsFunc(reachable, func(b Branch) bool { return allowed(b.id) }) {
		return nil, s.deny(ctx, by(session, "device.list", "device"), "forbidden", ErrForbidden)
	}
	devices, err := s.branches.Devices(ctx)
	if err != nil {
		return nil, err
	}
	devices = slices.DeleteFunc(devices, func(d branches.Device) bool { return !allowed(d.BranchID) })
	return s.withBranch(ctx, devices...)
}

// branchIDs relaciona el ID interno de cada sucursal con el público.
func (s *Service) branchIDs(ctx context.Context) (map[int64]uuid.UUID, error) {
	all, err := s.branches.List(ctx)
	if err != nil {
		return nil, err
	}
	publicIDs := make(map[int64]uuid.UUID, len(all))
	for _, b := range all {
		publicIDs[b.ID] = b.PublicID
	}
	return publicIDs, nil
}

func (s *Service) withBranch(ctx context.Context, list ...branches.Device) ([]Device, error) {
	publicIDs, err := s.branchIDs(ctx)
	if err != nil {
		return nil, err
	}
	devices := make([]Device, len(list))
	for i, d := range list {
		devices[i] = Device{Device: d, BranchPublicID: publicIDs[d.BranchID]}
	}
	return devices, nil
}

// AuthorizeDevice activa un equipo en espera en la sucursal que se indica.
func (s *Service) AuthorizeDevice(ctx context.Context, session identity.Session, id, branchID uuid.UUID) error {
	return s.changeDevice(ctx, session, authorizeDevice, id, func(s *Service, e *audit.Entry, d branches.Device, reachable []Branch) error {
		target, err := branchIn(reachable, branchID)
		if err != nil {
			return err
		}
		e.BranchID = target
		return s.branches.AuthorizeDevice(ctx, d, target)
	})
}

// MoveDevice cambia de sucursal cualquier equipo activo.
func (s *Service) MoveDevice(ctx context.Context, session identity.Session, id, branchID uuid.UUID) error {
	return s.changeDevice(ctx, session, moveDevice, id, func(s *Service, e *audit.Entry, d branches.Device, reachable []Branch) error {
		return s.moveTo(ctx, e, d, reachable, branchID)
	})
}

func (s *Service) moveTo(ctx context.Context, e *audit.Entry, d branches.Device, reachable []Branch, branchID uuid.UUID) error {
	target, err := branchIn(reachable, branchID)
	if err != nil {
		return err
	}
	e.BranchID = target
	return s.branches.MoveDevice(ctx, d, target)
}

// RevokeDevice bloquea un equipo para siempre y cierra sus sesiones.
func (s *Service) RevokeDevice(ctx context.Context, session identity.Session, id uuid.UUID) error {
	return s.changeDevice(ctx, session, revokeDevice, id, func(s *Service, _ *audit.Entry, d branches.Device, _ []Branch) error {
		if err := s.branches.RevokeDevice(ctx, d); err != nil {
			return err
		}
		return s.identity.CloseDeviceSessions(ctx, d.ID)
	})
}

// changeDevice retiene un equipo, comprueba que la persona puede cambiarlo en su sucursal actual y ejecuta el cambio.
func (s *Service) changeDevice(ctx context.Context, session identity.Session, action string, id uuid.UUID, fn func(*Service, *audit.Entry, branches.Device, []Branch) error) error {
	return s.change(ctx, by(session, action, "device"), func(s *Service, e *audit.Entry) error {
		device, err := s.branches.LockDevice(ctx, id)
		if err != nil {
			return err
		}
		e.EntityID, e.BranchID = device.PublicID, device.BranchID
		reachable, err := s.Branches(ctx, session.Person)
		if err != nil {
			return err
		}
		if err := authorize(session.Person, reachable, action, device.BranchID); err != nil {
			return err
		}
		return fn(s, e, device, reachable)
	})
}

// branchIn devuelve el ID de una sucursal si la persona la alcanza.
func branchIn(reachable []Branch, id uuid.UUID) (int64, error) {
	for _, b := range reachable {
		if b.PublicID == id {
			return b.id, nil
		}
	}
	return 0, ErrOutOfReach
}

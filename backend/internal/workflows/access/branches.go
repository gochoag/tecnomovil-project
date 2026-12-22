package access

import (
	"context"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

// AllBranches devuelve todas las sucursales, también las desactivadas.
func (s *Service) AllBranches(ctx context.Context, session identity.Session) ([]branches.Branch, error) {
	if err := authorize(session.Person, nil, listBranches, 0); err != nil {
		return nil, s.deny(ctx, by(session, listBranches, "branch"), "forbidden", err)
	}
	return s.branches.List(ctx)
}

// CreateBranch abre una sucursal con sus dos zonas.
func (s *Service) CreateBranch(ctx context.Context, session identity.Session, name string) (branches.Branch, error) {
	var created branches.Branch
	err := s.change(ctx, by(session, createBranch, "branch"), func(s *Service, e *audit.Entry) (err error) {
		if err := authorize(session.Person, nil, e.Action, 0); err != nil {
			return err
		}
		created, err = s.branches.Create(ctx, name)
		e.EntityID, e.BranchID, e.Changes = created.PublicID, created.ID, branches.Change{Name: &created.Name}
		return err
	})
	return created, err
}

// UpdateBranch cambia el nombre de una sucursal, la desactiva o la reactiva.
// shortcut: no mira si tiene la caja abierta o existencias; agregarlo con los módulos de caja e inventario.
func (s *Service) UpdateBranch(ctx context.Context, session identity.Session, id uuid.UUID, c branches.Change) (branches.Branch, error) {
	var updated branches.Branch
	err := s.change(ctx, by(session, updateBranch, "branch"), func(s *Service, e *audit.Entry) error {
		branch, err := s.branches.Find(ctx, id)
		if err != nil {
			return err
		}
		e.EntityID, e.BranchID = branch.PublicID, branch.ID
		reachable, err := s.Branches(ctx, session.Person)
		if err != nil {
			return err
		}
		if err := authorize(session.Person, reachable, e.Action, branch.ID); err != nil {
			return err
		}
		updated, err = s.branches.Update(ctx, branch.ID, c)
		if c.Name != nil {
			c.Name = &updated.Name
		}
		e.Changes = c
		return err
	})
	return updated, err
}

// by es la entrada de auditoría de lo que hace una persona desde su sesión.
func by(session identity.Session, action, entityType string) audit.Entry {
	return audit.Entry{EmployeeID: session.EmployeeID, DeviceID: session.DeviceID, Action: action, EntityType: entityType}
}

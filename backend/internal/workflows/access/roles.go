package access

import (
	"context"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

// Roles devuelve todos los puestos, también los desactivados, y los permisos que se les pueden dar.
func (s *Service) Roles(ctx context.Context, session identity.Session) ([]identity.Role, []string, error) {
	if err := s.authorizeRead(ctx, session.Person, by(session, listRoles, "role")); err != nil {
		return nil, nil, err
	}
	roles, err := s.identity.Roles(ctx)
	if err != nil {
		return nil, nil, err
	}
	permissions, err := s.identity.Permissions(ctx)
	return roles, permissions, err
}

// CreateRole crea un puesto con sus permisos.
func (s *Service) CreateRole(ctx context.Context, session identity.Session, name string, permissions []string) (identity.Role, error) {
	var created identity.Role
	err := s.change(ctx, by(session, createRole, "role"), func(s *Service, e *audit.Entry) (err error) {
		if err := authorize(session.Person, nil, e.Action, 0); err != nil {
			return err
		}
		created, err = s.identity.CreateRole(ctx, name, permissions)
		e.EntityID, e.Changes = created.PublicID, identity.RoleChange{Name: &created.Name, Permissions: created.Permissions}
		return err
	})
	return created, err
}

// UpdateRole cambia el nombre o los permisos de un puesto, lo desactiva o lo reactiva. Vale desde la siguiente petición.
func (s *Service) UpdateRole(ctx context.Context, session identity.Session, id uuid.UUID, c identity.RoleChange) (identity.Role, error) {
	var updated identity.Role
	err := s.change(ctx, by(session, updateRole, "role"), func(s *Service, e *audit.Entry) (err error) {
		e.EntityID = id
		if err := authorize(session.Person, nil, e.Action, 0); err != nil {
			return err
		}
		updated, err = s.identity.UpdateRole(ctx, id, c)
		if c.Name != nil {
			c.Name = &updated.Name
		}
		if c.Permissions != nil {
			c.Permissions = updated.Permissions
		}
		e.Changes = c
		return err
	})
	return updated, err
}

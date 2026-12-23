package identity

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity/internal/store"
	"github.com/gochoag/tecnomovil-project/backend/internal/shared/text"
)

var (
	ErrInvalidRoleName   = errors.New("el nombre del puesto debe tener entre 1 y 60 caracteres")
	ErrRoleNameTaken     = errors.New("otro puesto ya tiene ese nombre")
	ErrRoleInUse         = errors.New("alguien tiene ese puesto: primero hay que darle otro")
	ErrRoleInactive      = errors.New("el puesto está desactivado")
	ErrUnknownPermission = errors.New("ese permiso no existe o no se puede dar")
)

// Role es un puesto con los permisos que da.
type Role struct {
	PublicID    uuid.UUID
	Name        string
	IsActive    bool
	Permissions []string
}

// RoleChange son los datos que cambian de un puesto. Lo nulo queda igual; los permisos reemplazan a los que tenía.
type RoleChange struct {
	Name        *string  `json:"name,omitempty"`
	IsActive    *bool    `json:"is_active,omitempty"`
	Permissions []string `json:"permissions,omitzero"`
}

// Roles devuelve todos los puestos por nombre, también los desactivados.
func (s *Service) Roles(ctx context.Context) ([]Role, error) {
	return s.listRoles(ctx, nil)
}

func (s *Service) listRoles(ctx context.Context, id *uuid.UUID) ([]Role, error) {
	rows, err := s.queries.ListRoles(ctx, id)
	if err != nil {
		return nil, err
	}
	roles := make([]Role, len(rows))
	for i, row := range rows {
		roles[i] = Role(row)
	}
	return roles, nil
}

// CreateRole crea un puesto con sus permisos.
func (s *Service) CreateRole(ctx context.Context, name string, permissions []string) (Role, error) {
	name, err := normalizeRoleName(name)
	if err != nil {
		return Role{}, err
	}
	row, err := s.queries.InsertRole(ctx, name)
	if err != nil {
		return Role{}, roleTaken(err)
	}
	return s.saveRole(ctx, row.ID, row.PublicID, permissions)
}

// UpdateRole cambia un puesto. No lo desactiva mientras lo tenga una persona activa.
func (s *Service) UpdateRole(ctx context.Context, id uuid.UUID, c RoleChange) (Role, error) {
	if c.Name != nil {
		name, err := normalizeRoleName(*c.Name)
		if err != nil {
			return Role{}, err
		}
		c.Name = &name
	}
	role, err := s.queries.LockRole(ctx, id)
	if err != nil {
		return Role{}, found(err)
	}
	if role.IsActive && c.IsActive != nil && !*c.IsActive {
		// Después de retenerlo: ya se ve a quien lo recibió mientras se esperaba.
		if used, err := s.queries.IsRoleInUse(ctx, role.ID); err != nil {
			return Role{}, err
		} else if used {
			return Role{}, ErrRoleInUse
		}
	}
	if err := s.queries.UpdateRole(ctx, store.UpdateRoleParams{ID: role.ID, Name: c.Name, IsActive: c.IsActive}); err != nil {
		return Role{}, roleTaken(err)
	}
	return s.saveRole(ctx, role.ID, id, c.Permissions)
}

// saveRole reemplaza los permisos de un puesto, si no son nulos, y lo devuelve como quedó.
func (s *Service) saveRole(ctx context.Context, id int64, publicID uuid.UUID, permissions []string) (Role, error) {
	if permissions != nil {
		offered, err := s.Permissions(ctx)
		if err != nil {
			return Role{}, err
		}
		if slices.ContainsFunc(permissions, func(code string) bool { return !slices.Contains(offered, code) }) {
			return Role{}, ErrUnknownPermission
		}
		if err := s.queries.RemovePermissionsExcept(ctx, store.RemovePermissionsExceptParams{RoleID: id, Kept: permissions}); err != nil {
			return Role{}, err
		}
		if err := s.queries.AddPermissions(ctx, store.AddPermissionsParams{RoleID: id, Codes: permissions}); err != nil {
			return Role{}, err
		}
	}
	roles, err := s.listRoles(ctx, &publicID)
	if err != nil {
		return Role{}, err
	}
	return roles[0], nil
}

func normalizeRoleName(name string) (string, error) {
	name, ok := text.Line(name, 60)
	if !ok {
		return "", ErrInvalidRoleName
	}
	return name, nil
}

func roleTaken(err error) error {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.ConstraintName == "roles_name_uidx" {
		return ErrRoleNameTaken
	}
	return err
}

func found(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

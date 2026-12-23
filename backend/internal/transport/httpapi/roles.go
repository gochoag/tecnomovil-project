package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

type roleBody struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	IsActive    bool      `json:"is_active"`
	Permissions []string  `json:"permissions" nullable:"false" example:"device.revoke"`
}

type roleOutput struct {
	Body roleBody
}

type rolesOutput struct {
	Body struct {
		Roles       []roleBody `json:"roles" nullable:"false"`
		Permissions []string   `json:"permissions" nullable:"false" doc:"Los que se pueden dar a un puesto. Lo que no se puede delegar no está."`
	}
}

type createRoleInput struct {
	Body struct {
		Name        string   `json:"name" doc:"Entre 1 y 60 caracteres."`
		Permissions []string `json:"permissions,omitempty" nullable:"false"`
	}
}

type updateRoleInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name        *string  `json:"name,omitempty" doc:"Entre 1 y 60 caracteres."`
		IsActive    *bool    `json:"is_active,omitempty" doc:"role_in_use: no se desactiva mientras lo tenga una persona activa."`
		Permissions []string `json:"permissions,omitempty" nullable:"false" doc:"Reemplazan a los que tenía. Vacío los quita todos."`
	}
}

func registerRoles(api huma.API, svc *access.Service) {
	group := sessionGroup(api, svc, web, false)

	huma.Register(group, huma.Operation{
		OperationID: "list-roles", Method: http.MethodGet, Path: "/roles",
		Summary: "Todos los puestos y los permisos que se les pueden dar", Description: "Solo la dueña o el dueño.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, _ *struct{}) (*rolesOutput, error) {
		roles, permissions, err := svc.Roles(ctx, sessionFrom(ctx))
		if err != nil {
			return nil, err
		}
		out := &rolesOutput{}
		out.Body.Permissions = permissions
		out.Body.Roles = make([]roleBody, len(roles))
		for i, r := range roles {
			out.Body.Roles[i] = newRoleBody(r)
		}
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "create-role", Method: http.MethodPost, Path: "/roles",
		Summary: "Crear un puesto", Description: "Solo la dueña o el dueño.",
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *createRoleInput) (*roleOutput, error) {
		role, err := svc.CreateRole(ctx, sessionFrom(ctx), in.Body.Name, in.Body.Permissions)
		if err != nil {
			return nil, err
		}
		return &roleOutput{newRoleBody(role)}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "update-role", Method: http.MethodPatch, Path: "/roles/{id}",
		Summary: "Renombrar, desactivar o reactivar un puesto, o cambiar sus permisos", Description: "Solo la dueña o el dueño.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *updateRoleInput) (*roleOutput, error) {
		role, err := svc.UpdateRole(ctx, sessionFrom(ctx), in.ID, identity.RoleChange{
			Name: in.Body.Name, IsActive: in.Body.IsActive, Permissions: in.Body.Permissions,
		})
		if err != nil {
			return nil, err
		}
		return &roleOutput{newRoleBody(role)}, nil
	})
}

func newRoleBody(r identity.Role) roleBody {
	return roleBody{ID: r.PublicID, Name: r.Name, IsActive: r.IsActive, Permissions: r.Permissions}
}

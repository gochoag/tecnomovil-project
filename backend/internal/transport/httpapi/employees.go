package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

type employeeBody struct {
	ID       uuid.UUID        `json:"id"`
	FullName string           `json:"full_name"`
	Username string           `json:"username"`
	Email    string           `json:"email,omitempty"`
	IsOwner  bool             `json:"is_owner" doc:"Puede todo en todas las sucursales y no tiene puestos."`
	IsActive bool             `json:"is_active" doc:"Falso si está de baja."`
	Branches []employeeBranch `json:"branches" nullable:"false" doc:"Su puesto en cada sucursal donde trabaja."`
}

type employeeBranch struct {
	BranchID uuid.UUID `json:"branch_id"`
	RoleID   uuid.UUID `json:"role_id"`
}

type employeesOutput struct {
	Body struct {
		Employees []employeeBody `json:"employees" nullable:"false"`
	}
}

type createEmployeeInput struct {
	Body struct {
		FullName string `json:"full_name" doc:"Entre 1 y 120 caracteres."`
		Username string `json:"username" doc:"Entre 3 y 40: letras sin tilde, números, punto, guion o guion bajo."`
		Email    string `json:"email,omitempty"`
	}
}

type createEmployeeOutput struct {
	Body struct {
		ID                uuid.UUID `json:"id"`
		TemporaryPassword string    `json:"temporary_password" doc:"Solo se entrega aquí. Vence en 24 horas y hay que cambiarla al ingresar."`
	}
}

type temporaryPasswordOutput struct {
	Body struct {
		TemporaryPassword string `json:"temporary_password" doc:"Solo se entrega aquí. Vence en 24 horas y hay que cambiarla al ingresar."`
	}
}

func newTemporaryPassword(password string, err error) (*temporaryPasswordOutput, error) {
	if err != nil {
		return nil, err
	}
	out := &temporaryPasswordOutput{}
	out.Body.TemporaryPassword = password
	return out, nil
}

type employeeInput struct {
	ID uuid.UUID `path:"id"`
}

type updateEmployeeInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		FullName *string `json:"full_name,omitempty" doc:"Entre 1 y 120 caracteres."`
		Username *string `json:"username,omitempty" doc:"Entre 3 y 40: letras sin tilde, números, punto, guion o guion bajo."`
		Email    *string `json:"email,omitempty" doc:"Vacío lo quita."`
	}
}

type employeeBranchInput struct {
	ID       uuid.UUID `path:"id"`
	BranchID uuid.UUID `path:"branch_id"`
}

type assignEmployeeInput struct {
	ID       uuid.UUID `path:"id"`
	BranchID uuid.UUID `path:"branch_id"`
	Body     struct {
		RoleID uuid.UUID `json:"role_id"`
	}
}

type employeeSessionBody struct {
	ID        uuid.UUID   `json:"id"`
	Device    *deviceBody `json:"device,omitempty" doc:"Falta en la web."`
	CreatedAt time.Time   `json:"created_at" doc:"Cuándo ingresó con su clave."`
	ExpiresAt time.Time   `json:"expires_at"`
}

type employeeSessionsOutput struct {
	Body struct {
		Sessions []employeeSessionBody `json:"sessions" nullable:"false"`
	}
}

type employeeSessionInput struct {
	ID        uuid.UUID `path:"id"`
	SessionID uuid.UUID `path:"session_id"`
}

func registerEmployees(api huma.API, svc *access.Service) {
	group := sessionGroup(api, svc, web, false)
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	conflict := append(errs, http.StatusConflict)

	huma.Register(group, huma.Operation{
		OperationID: "list-employees", Method: http.MethodGet, Path: "/employees",
		Summary: "Todas las personas, también las que están de baja", Description: "Solo la dueña o el dueño.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, _ *struct{}) (*employeesOutput, error) {
		list, err := svc.Employees(ctx, sessionFrom(ctx))
		if err != nil {
			return nil, err
		}
		out := &employeesOutput{}
		out.Body.Employees = make([]employeeBody, len(list))
		for i, e := range list {
			body := employeeBody{
				ID: e.EmployeePublicID, FullName: e.FullName, Username: e.Username, Email: e.Email,
				IsOwner: e.IsOwner, IsActive: e.IsActive, Branches: make([]employeeBranch, len(e.Jobs)),
			}
			for j, job := range e.Jobs {
				body.Branches[j] = employeeBranch{BranchID: job.BranchPublicID, RoleID: job.RolePublicID}
			}
			out.Body.Employees[i] = body
		}
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "create-employee", Method: http.MethodPost, Path: "/employees",
		Summary: "Registrar a una persona", Description: "Nace sin puestos y con una clave temporal. A una dueña o un dueño se registra solo desde el servidor. Solo la dueña o el dueño.",
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *createEmployeeInput) (*createEmployeeOutput, error) {
		id, password, err := svc.CreateEmployee(ctx, sessionFrom(ctx), identity.Profile{
			FullName: in.Body.FullName, Username: in.Body.Username, Email: in.Body.Email,
		})
		if err != nil {
			return nil, err
		}
		out := &createEmployeeOutput{}
		out.Body.ID, out.Body.TemporaryPassword = id, password
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "update-employee", Method: http.MethodPatch, Path: "/employees/{id}",
		Summary: "Corregir el nombre, el usuario o el correo de una persona", Description: "Solo la dueña o el dueño.",
		DefaultStatus: http.StatusNoContent, Errors: conflict,
	}, func(ctx context.Context, in *updateEmployeeInput) (*struct{}, error) {
		return nil, svc.UpdateEmployee(ctx, sessionFrom(ctx), in.ID, identity.ProfileChange{
			FullName: in.Body.FullName, Username: in.Body.Username, Email: in.Body.Email,
		})
	})

	huma.Register(group, huma.Operation{
		OperationID: "deactivate-employee", Method: http.MethodPost, Path: "/employees/{id}/deactivation",
		Summary:       "Dar de baja a una persona",
		Description:   "Cierra sus sesiones y conserva sus puestos. own_account: nadie se da de baja a sí mismo. Solo la dueña o el dueño.",
		DefaultStatus: http.StatusNoContent, Errors: conflict,
	}, func(ctx context.Context, in *employeeInput) (*struct{}, error) {
		return nil, svc.DeactivateEmployee(ctx, sessionFrom(ctx), in.ID)
	})

	huma.Register(group, huma.Operation{
		OperationID: "reactivate-employee", Method: http.MethodPost, Path: "/employees/{id}/reactivation",
		Summary:     "Reactivar a una persona",
		Description: "Vuelve con los puestos que tenía y una clave temporal nueva. Solo la dueña o el dueño.",
		Errors:      conflict,
	}, func(ctx context.Context, in *employeeInput) (*temporaryPasswordOutput, error) {
		return newTemporaryPassword(svc.ReactivateEmployee(ctx, sessionFrom(ctx), in.ID))
	})

	huma.Register(group, huma.Operation{
		OperationID: "reset-employee-password", Method: http.MethodPost, Path: "/employees/{id}/temporary-password",
		Summary:     "Dar una clave temporal a una persona",
		Description: "Cierra sus sesiones. own_account: la propia se cambia en /session/password. Solo la dueña o el dueño.",
		Errors:      conflict,
	}, func(ctx context.Context, in *employeeInput) (*temporaryPasswordOutput, error) {
		return newTemporaryPassword(svc.ResetEmployeePassword(ctx, sessionFrom(ctx), in.ID))
	})

	huma.Register(group, huma.Operation{
		OperationID: "assign-employee", Method: http.MethodPut, Path: "/employees/{id}/branches/{branch_id}",
		Summary: "Dar a una persona un puesto en una sucursal", Description: "Reemplaza el que tenía ahí. Solo la dueña o el dueño.",
		DefaultStatus: http.StatusNoContent, Errors: conflict,
	}, func(ctx context.Context, in *assignEmployeeInput) (*struct{}, error) {
		return nil, svc.AssignEmployee(ctx, sessionFrom(ctx), in.ID, in.BranchID, in.Body.RoleID)
	})

	huma.Register(group, huma.Operation{
		OperationID: "unassign-employee", Method: http.MethodDelete, Path: "/employees/{id}/branches/{branch_id}",
		Summary:       "Quitar a una persona su puesto en una sucursal",
		Description:   "Su sesión en los equipos de ahí deja de servir. Solo la dueña o el dueño.",
		DefaultStatus: http.StatusNoContent, Errors: errs,
	}, func(ctx context.Context, in *employeeBranchInput) (*struct{}, error) {
		return nil, svc.UnassignEmployee(ctx, sessionFrom(ctx), in.ID, in.BranchID)
	})

	huma.Register(group, huma.Operation{
		OperationID: "list-employee-sessions", Method: http.MethodGet, Path: "/employees/{id}/sessions",
		Summary: "Sesiones abiertas de una persona", Description: "Solo la dueña o el dueño.", Errors: errs,
	}, func(ctx context.Context, in *employeeInput) (*employeeSessionsOutput, error) {
		list, err := svc.EmployeeSessions(ctx, sessionFrom(ctx), in.ID)
		if err != nil {
			return nil, err
		}
		out := &employeeSessionsOutput{}
		out.Body.Sessions = make([]employeeSessionBody, len(list))
		for i, s := range list {
			body := employeeSessionBody{ID: s.PublicID, CreatedAt: s.CreatedAt, ExpiresAt: s.ExpiresAt}
			if s.Device != nil {
				device := newDeviceBody(*s.Device)
				body.Device = &device
			}
			out.Body.Sessions[i] = body
		}
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "close-employee-session", Method: http.MethodDelete, Path: "/employees/{id}/sessions/{session_id}",
		Summary: "Cerrar una sesión de una persona", Description: "Solo la dueña o el dueño.",
		DefaultStatus: http.StatusNoContent, Errors: errs,
	}, func(ctx context.Context, in *employeeSessionInput) (*struct{}, error) {
		return nil, svc.CloseEmployeeSession(ctx, sessionFrom(ctx), in.ID, in.SessionID)
	})

	huma.Register(group, huma.Operation{
		OperationID: "close-employee-sessions", Method: http.MethodDelete, Path: "/employees/{id}/sessions",
		Summary: "Cerrar todas las sesiones de una persona", Description: "Si son las propias, sigue abierta la que se está usando. Solo la dueña o el dueño.",
		DefaultStatus: http.StatusNoContent, Errors: errs,
	}, func(ctx context.Context, in *employeeInput) (*struct{}, error) {
		return nil, svc.CloseEmployeeSessions(ctx, sessionFrom(ctx), in.ID)
	})
}

package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

type branchBody struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	IsActive bool      `json:"is_active"`
}

type branchOutput struct {
	Body branchBody
}

type branchesOutput struct {
	Body struct {
		Branches []branchBody `json:"branches" nullable:"false"`
	}
}

type createBranchInput struct {
	Body struct {
		Name string `json:"name" doc:"Entre 1 y 60 caracteres."`
	}
}

type updateBranchInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name     *string `json:"name,omitempty" doc:"Entre 1 y 60 caracteres."`
		IsActive *bool   `json:"is_active,omitempty" doc:"Desactivada, nadie ingresa en sus equipos."`
	}
}

func registerBranches(api huma.API, svc *access.Service) {
	group := sessionGroup(api, svc, web, false)

	huma.Register(group, huma.Operation{
		OperationID: "list-branches", Method: http.MethodGet, Path: "/branches",
		Summary: "Todas las sucursales, también las desactivadas", Description: "Solo la dueña o el dueño.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, _ *struct{}) (*branchesOutput, error) {
		list, err := svc.AllBranches(ctx, sessionFrom(ctx))
		if err != nil {
			return nil, err
		}
		out := &branchesOutput{}
		out.Body.Branches = make([]branchBody, len(list))
		for i, b := range list {
			out.Body.Branches[i] = newBranchBody(b)
		}
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "create-branch", Method: http.MethodPost, Path: "/branches",
		Summary: "Crear una sucursal", Description: "Nace con sus zonas de venta y de inspección. Solo la dueña o el dueño.",
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict},
	}, func(ctx context.Context, in *createBranchInput) (*branchOutput, error) {
		branch, err := svc.CreateBranch(ctx, sessionFrom(ctx), in.Body.Name)
		if err != nil {
			return nil, err
		}
		return &branchOutput{newBranchBody(branch)}, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "update-branch", Method: http.MethodPatch, Path: "/branches/{id}",
		Summary: "Renombrar, desactivar o reactivar una sucursal", Description: "Solo la dueña o el dueño.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *updateBranchInput) (*branchOutput, error) {
		branch, err := svc.UpdateBranch(ctx, sessionFrom(ctx), in.ID, branches.Change{Name: in.Body.Name, IsActive: in.Body.IsActive})
		if err != nil {
			return nil, err
		}
		return &branchOutput{newBranchBody(branch)}, nil
	})
}

func newBranchBody(b branches.Branch) branchBody {
	return branchBody{ID: b.PublicID, Name: b.Name, IsActive: b.IsActive}
}

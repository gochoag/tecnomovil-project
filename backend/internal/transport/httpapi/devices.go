package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

type deviceBody struct {
	ID         uuid.UUID  `json:"id"`
	BranchID   uuid.UUID  `json:"branch_id" doc:"En espera es provisional: la elige quien lo autoriza."`
	Code       string     `json:"code" doc:"Prefijo de sus recibos." example:"P1"`
	Name       string     `json:"name"`
	Platform   string     `json:"platform" enum:"windows,android"`
	Status     string     `json:"status" enum:"pending,active,revoked"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty" doc:"Último ingreso o cambio de persona."`
}

func newDeviceBody(d access.Device) deviceBody {
	return deviceBody{
		ID: d.PublicID, BranchID: d.BranchPublicID, Code: d.Code, Name: d.Name,
		Platform: d.Platform, Status: d.Status, LastSeenAt: d.LastSeenAt,
	}
}

type devicesOutput struct {
	Body struct {
		Devices []deviceBody `json:"devices" nullable:"false"`
	}
}

type deviceInput struct {
	ID uuid.UUID `path:"id"`
}

type deviceBranchInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		BranchID uuid.UUID `json:"branch_id"`
	}
}

func registerDevices(api huma.API, svc *access.Service) {
	group := sessionGroup(api, svc, web, false)
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict}

	huma.Register(group, huma.Operation{
		OperationID: "list-devices", Method: http.MethodGet, Path: "/devices",
		Summary: "Equipos de las sucursales donde la persona puede bloquearlos",
		Errors:  []int{http.StatusUnauthorized, http.StatusForbidden},
	}, func(ctx context.Context, _ *struct{}) (*devicesOutput, error) {
		list, err := svc.Devices(ctx, sessionFrom(ctx))
		if err != nil {
			return nil, err
		}
		out := &devicesOutput{}
		out.Body.Devices = make([]deviceBody, len(list))
		for i, d := range list {
			out.Body.Devices[i] = newDeviceBody(d)
		}
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "authorize-device", Method: http.MethodPost, Path: "/devices/{id}/authorization",
		Summary: "Autorizar un equipo en espera en una sucursal", Description: "Solo la dueña o el dueño.",
		DefaultStatus: http.StatusNoContent, Errors: errs,
	}, func(ctx context.Context, in *deviceBranchInput) (*struct{}, error) {
		return nil, svc.AuthorizeDevice(ctx, sessionFrom(ctx), in.ID, in.Body.BranchID)
	})

	huma.Register(group, huma.Operation{
		OperationID: "move-device", Method: http.MethodPut, Path: "/devices/{id}/branch",
		Summary: "Cambiar de sucursal un equipo", Description: "Solo la dueña o el dueño.",
		DefaultStatus: http.StatusNoContent, Errors: errs,
	}, func(ctx context.Context, in *deviceBranchInput) (*struct{}, error) {
		return nil, svc.MoveDevice(ctx, sessionFrom(ctx), in.ID, in.Body.BranchID)
	})

	huma.Register(group, huma.Operation{
		OperationID: "revoke-device", Method: http.MethodPost, Path: "/devices/{id}/revocation",
		Summary: "Bloquear un equipo", Description: "Cierra sus sesiones. No vuelve a servir: si aparece, se registra como nuevo.",
		DefaultStatus: http.StatusNoContent, Errors: errs,
	}, func(ctx context.Context, in *deviceInput) (*struct{}, error) {
		return nil, svc.RevokeDevice(ctx, sessionFrom(ctx), in.ID)
	})
}

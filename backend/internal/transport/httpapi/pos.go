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

type enrollDeviceInput struct {
	Body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Name     string `json:"name" doc:"Entre 1 y 60 caracteres. Es lo que ve quien lo autoriza." example:"Celular de Luis"`
		Platform string `json:"platform" enum:"windows,android"`
	}
}

type enrollDeviceOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		DeviceCredential string `json:"device_credential" doc:"Solo se entrega aquí. El equipo la guarda cifrada."`
	}
}

type posSignInInput struct {
	Body struct {
		DeviceCredential string `json:"device_credential"`
		Username         string `json:"username"`
		Password         string `json:"password"`
	}
}

type switchPersonInput struct {
	Body struct {
		DeviceCredential string `json:"device_credential"`
		Username         string `json:"username"`
		PIN              string `json:"pin"`
	}
}

type posSessionOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Token     string    `json:"token" doc:"Va en Authorization: Bearer. Reemplaza al anterior de esa persona en el equipo."`
		ExpiresAt time.Time `json:"expires_at" doc:"12 horas después de ingresar con la clave."`
	}
}

func newPOSSession(opened identity.OpenedSession, err error) (*posSessionOutput, error) {
	if err != nil {
		return nil, err
	}
	out := &posSessionOutput{CacheControl: "no-store"}
	out.Body.Token, out.Body.ExpiresAt = opened.Token, opened.ExpiresAt
	return out, nil
}

type moveOwnDeviceInput struct {
	Body struct {
		BranchID uuid.UUID `json:"branch_id"`
	}
}

func registerPOS(api huma.API, svc *access.Service) {
	errs := []int{http.StatusUnauthorized, http.StatusForbidden}

	huma.Register(api, huma.Operation{
		OperationID: "enroll-device", Method: http.MethodPost, Path: "/pos/device",
		Summary:       "Registrar un equipo nuevo",
		Description:   "Queda en espera hasta que lo autoriza la dueña o el dueño. password_change_required: la persona tiene una clave temporal y antes debe poner la suya.",
		DefaultStatus: http.StatusCreated, Errors: errs,
	}, func(ctx context.Context, in *enrollDeviceInput) (*enrollDeviceOutput, error) {
		credential, err := svc.EnrollDevice(ctx, in.Body.Username, in.Body.Password, in.Body.Name, in.Body.Platform)
		if err != nil {
			return nil, err
		}
		out := &enrollDeviceOutput{CacheControl: "no-store"}
		out.Body.DeviceCredential = credential
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "sign-in-pos", Method: http.MethodPost, Path: "/pos/session", Summary: "Ingresar en el POS con la clave",
		Description:   "device_pending: el equipo espera autorización. device_revoked: hay que registrarlo como nuevo. forbidden: la persona no trabaja en esa sucursal.",
		DefaultStatus: http.StatusCreated, Errors: errs,
	}, func(ctx context.Context, in *posSignInInput) (*posSessionOutput, error) {
		return newPOSSession(svc.SignInPOS(ctx, in.Body.DeviceCredential, in.Body.Username, in.Body.Password))
	})

	huma.Register(api, huma.Operation{
		OperationID: "switch-person", Method: http.MethodPost, Path: "/pos/session/switch", Summary: "Cambiar de persona con el PIN",
		Description:   "password_sign_in_required: esa persona no tiene PIN o no ingresó con su clave en este equipo en las últimas 12 horas.",
		DefaultStatus: http.StatusCreated, Errors: errs,
	}, func(ctx context.Context, in *switchPersonInput) (*posSessionOutput, error) {
		return newPOSSession(svc.SwitchPerson(ctx, in.Body.DeviceCredential, in.Body.Username, in.Body.PIN))
	})

	huma.Register(sessionGroup(api, svc, pos, false), huma.Operation{
		OperationID: "move-own-device", Method: http.MethodPut, Path: "/pos/device/branch",
		Summary:       "Cambiar de sucursal este celular",
		Description:   "Entre dos donde trabaja la persona. Una PC se mueve solo desde la web.",
		DefaultStatus: http.StatusNoContent, Errors: append(errs, http.StatusNotFound),
	}, func(ctx context.Context, in *moveOwnDeviceInput) (*struct{}, error) {
		return nil, svc.MoveOwnDevice(ctx, sessionFrom(ctx), in.Body.BranchID)
	})
}

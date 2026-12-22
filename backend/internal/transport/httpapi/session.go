package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

// Los dos esquemas de OpenAPI: la web lleva la sesión en una cookie y el POS, en Authorization.
const (
	sessionCookie = "session"
	posToken      = "pos"
)

// clients dice desde dónde se acepta la sesión en un grupo de rutas.
type clients int

const (
	web clients = 1 << iota
	pos
)

type sessionKey struct{}

// sessionFrom devuelve la sesión que dejó requireSession.
func sessionFrom(ctx context.Context) identity.Session {
	return ctx.Value(sessionKey{}).(identity.Session)
}

// requireSession exige una sesión vigente. Con una clave temporal solo deja pasar las rutas que sirven para cambiarla.
func requireSession(api huma.API, svc *access.Service, from clients, allowTemporary bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		ctx.SetHeader("Cache-Control", "no-store")
		var session identity.Session
		err := identity.ErrNoSession
		if token, onPOS := strings.CutPrefix(ctx.Header("Authorization"), "Bearer "); onPOS {
			if from&pos != 0 {
				session, err = svc.POSSession(ctx.Context(), token)
			}
		} else if cookie, cookieErr := huma.ReadCookie(ctx, sessionCookie); cookieErr == nil && from&web != 0 {
			session, err = svc.Session(ctx.Context(), cookie.Value)
		}
		if err == nil && session.MustChangePassword && !allowTemporary {
			err = identity.ErrTemporaryPassword
		}
		if err != nil {
			huma.WriteErr(api, ctx, http.StatusInternalServerError, "", err)
			return
		}
		next(huma.WithValue(ctx, sessionKey{}, session))
	}
}

type signInInput struct {
	Body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
}

type cookieOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
}

type sessionOutput struct {
	Body struct {
		Employee struct {
			ID       uuid.UUID `json:"id"`
			FullName string    `json:"full_name"`
			Username string    `json:"username"`
			IsOwner  bool      `json:"is_owner" doc:"Puede todo en todas las sucursales."`
			HasPIN   bool      `json:"has_pin"`
		} `json:"employee"`
		Device             *deviceBody     `json:"device,omitempty" doc:"Falta en la web."`
		MustChangePassword bool            `json:"must_change_password" doc:"La clave es temporal: las demás rutas responden password_change_required."`
		Branches           []sessionBranch `json:"branches" nullable:"false"`
	}
}

type sessionBranch struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Role string    `json:"role,omitempty" doc:"Nombre del puesto. Falta en la dueña o el dueño."`
	// La dueña o el dueño los recibe todos: el cliente pregunta lo mismo para cualquier persona.
	Permissions []string `json:"permissions" nullable:"false" doc:"Lo que puede hacer ahí. Lo que solo puede la dueña o el dueño no está: lo dice is_owner." example:"device.revoke"`
}

type changePasswordInput struct {
	Body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password" doc:"Entre 10 y 128 caracteres."`
	}
}

type changePINInput struct {
	Body struct {
		Password string `json:"password"`
		PIN      string `json:"pin" doc:"4 números, sin repetir uno solo ni ponerlos en orden."`
	}
}

func registerSession(api huma.API, svc *access.Service, webOrigin string) {
	cookie := func(value string, expires time.Time) *cookieOutput {
		return &cookieOutput{SetCookie: http.Cookie{
			Name: sessionCookie, Value: value, Path: "/", Expires: expires, HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			// En desarrollo la web va por http.
			Secure: strings.HasPrefix(webOrigin, "https://"),
		}}
	}

	huma.Register(api, huma.Operation{
		OperationID: "sign-in", Method: http.MethodPost, Path: "/session", Summary: "Ingresar en la web",
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, in *signInInput) (*cookieOutput, error) {
		opened, err := svc.SignIn(ctx, in.Body.Username, in.Body.Password)
		if err != nil {
			return nil, err
		}
		return cookie(opened.Token, opened.ExpiresAt), nil
	})

	signedIn := sessionGroup(api, svc, web|pos, true)

	huma.Register(signedIn, huma.Operation{
		OperationID: "get-session", Method: http.MethodGet, Path: "/session", Summary: "Sesión actual",
		Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*sessionOutput, error) {
		session := sessionFrom(ctx)
		branches, err := svc.Branches(ctx, session.Person)
		if err != nil {
			return nil, err
		}
		out := &sessionOutput{}
		out.Body.Employee.ID = session.EmployeePublicID
		out.Body.Employee.FullName = session.FullName
		out.Body.Employee.Username = session.Username
		out.Body.Employee.IsOwner = session.IsOwner
		out.Body.Employee.HasPIN = session.HasPIN
		out.Body.MustChangePassword = session.MustChangePassword
		out.Body.Branches = make([]sessionBranch, len(branches))
		for i, b := range branches {
			out.Body.Branches[i] = sessionBranch{ID: b.PublicID, Name: b.Name, Role: b.Role, Permissions: b.Permissions}
		}
		if session.DeviceID != 0 {
			device, err := svc.SessionDevice(ctx, session)
			if err != nil {
				return nil, err
			}
			body := newDeviceBody(device)
			out.Body.Device = &body
		}
		return out, nil
	})

	huma.Register(signedIn, huma.Operation{
		OperationID: "sign-out", Method: http.MethodDelete, Path: "/session", Summary: "Cerrar sesión",
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*cookieOutput, error) {
		if err := svc.SignOut(ctx, sessionFrom(ctx)); err != nil {
			return nil, err
		}
		return cookie("", time.Unix(1, 0)), nil
	})

	huma.Register(signedIn, huma.Operation{
		OperationID: "change-password", Method: http.MethodPut, Path: "/session/password",
		Summary: "Cambiar la clave propia", Description: "Cierra las demás sesiones de la persona.",
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests},
	}, func(ctx context.Context, in *changePasswordInput) (*struct{}, error) {
		return nil, svc.ChangePassword(ctx, sessionFrom(ctx), in.Body.CurrentPassword, in.Body.NewPassword)
	})

	huma.Register(sessionGroup(api, svc, web|pos, false), huma.Operation{
		OperationID: "change-pin", Method: http.MethodPut, Path: "/session/pin", Summary: "Cambiar el PIN propio",
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests},
	}, func(ctx context.Context, in *changePINInput) (*struct{}, error) {
		return nil, svc.ChangePIN(ctx, sessionFrom(ctx), in.Body.Password, in.Body.PIN)
	})
}

// sessionGroup agrupa rutas que exigen una sesión. Administrar es solo de la web: en el POS basta un PIN de 4 números.
func sessionGroup(api huma.API, svc *access.Service, from clients, allowTemporary bool) huma.API {
	group := huma.NewGroup(api)
	group.UseMiddleware(requireSession(api, svc, from, allowTemporary))
	var security []map[string][]string
	if from&web != 0 {
		security = append(security, map[string][]string{sessionCookie: {}})
	}
	if from&pos != 0 {
		security = append(security, map[string][]string{posToken: {}})
	}
	group.UseSimpleModifier(func(op *huma.Operation) { op.Security = security })
	return group
}

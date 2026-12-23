package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/catalog"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/correlation"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

var (
	errDatabaseUnavailable = errors.New("la base no responde")
	errCrossOrigin         = errors.New("petición de otro sitio web")
)

// Único lugar donde un error de negocio se vuelve respuesta. Lo que no está aquí es un 500 sin detalle.
var translations = []struct {
	err    error
	status int
	code   string
}{
	{errDatabaseUnavailable, http.StatusServiceUnavailable, "database_unavailable"},
	{errCrossOrigin, http.StatusForbidden, "cross_origin_forbidden"},
	{access.ErrInvalidCredentials, http.StatusUnauthorized, "invalid_credentials"},
	{access.ErrSamePassword, http.StatusUnprocessableEntity, "same_password"},
	{access.ErrOwnAccount, http.StatusConflict, "own_account"},
	{access.ErrForbidden, http.StatusForbidden, "forbidden"},
	// Iguales a propósito: lo que está fuera de su alcance no se distingue de lo que no existe.
	{access.ErrOutOfReach, http.StatusNotFound, "not_found"},
	{branches.ErrNotFound, http.StatusNotFound, "not_found"},
	{branches.ErrInvalidName, http.StatusUnprocessableEntity, "invalid_name"},
	{branches.ErrNameTaken, http.StatusConflict, "branch_name_taken"},
	{branches.ErrDevicePending, http.StatusForbidden, "device_pending"},
	{branches.ErrDeviceRevoked, http.StatusForbidden, "device_revoked"},
	{branches.ErrDeviceStatus, http.StatusConflict, "device_status_conflict"},
	{identity.ErrNoSession, http.StatusUnauthorized, "session_required"},
	{identity.ErrWrongPassword, http.StatusForbidden, "wrong_password"},
	{identity.ErrTemporaryPassword, http.StatusForbidden, "password_change_required"},
	{identity.ErrNoAttempts, http.StatusTooManyRequests, "too_many_attempts"},
	{identity.ErrPasswordRequired, http.StatusForbidden, "password_sign_in_required"},
	{identity.ErrWeakPassword, http.StatusUnprocessableEntity, "weak_password"},
	{identity.ErrWeakPIN, http.StatusUnprocessableEntity, "weak_pin"},
	{identity.ErrNotFound, http.StatusNotFound, "not_found"},
	{identity.ErrInvalidName, http.StatusUnprocessableEntity, "invalid_name"},
	{identity.ErrInvalidUsername, http.StatusUnprocessableEntity, "invalid_username"},
	{identity.ErrInvalidEmail, http.StatusUnprocessableEntity, "invalid_email"},
	{identity.ErrUsernameTaken, http.StatusConflict, "username_taken"},
	{identity.ErrEmailTaken, http.StatusConflict, "email_taken"},
	{identity.ErrEmployeeStatus, http.StatusConflict, "employee_status_conflict"},
	{identity.ErrOwnerJob, http.StatusConflict, "owner_without_role"},
	{identity.ErrInvalidRoleName, http.StatusUnprocessableEntity, "invalid_name"},
	{identity.ErrRoleNameTaken, http.StatusConflict, "role_name_taken"},
	{identity.ErrRoleInUse, http.StatusConflict, "role_in_use"},
	{identity.ErrRoleInactive, http.StatusConflict, "role_inactive"},
	{identity.ErrUnknownPermission, http.StatusUnprocessableEntity, "unknown_permission"},
	{catalog.ErrNotFound, http.StatusNotFound, "not_found"},
	{catalog.ErrInvalidName, http.StatusUnprocessableEntity, "invalid_name"},
	{catalog.ErrInvalidBarcode, http.StatusUnprocessableEntity, "invalid_barcode"},
	{catalog.ErrOpenBox, http.StatusUnprocessableEntity, "invalid_open_box"},
	{catalog.ErrCategoryTaken, http.StatusConflict, "category_name_taken"},
	{catalog.ErrBrandTaken, http.StatusConflict, "brand_name_taken"},
	{catalog.ErrProductTaken, http.StatusConflict, "product_name_taken"},
	{catalog.ErrVariantTaken, http.StatusConflict, "variant_name_taken"},
	{catalog.ErrBarcodeTaken, http.StatusConflict, "barcode_taken"},
	{catalog.ErrCategoryInactive, http.StatusConflict, "category_inactive"},
	{catalog.ErrBrandInactive, http.StatusConflict, "brand_inactive"},
	{catalog.ErrTaxClassInactive, http.StatusConflict, "tax_class_inactive"},
	{catalog.ErrVariantInUse, http.StatusConflict, "variant_in_use"},
}

// apiError es el cuerpo de toda respuesta de error.
type apiError struct {
	Status        int          `json:"status"`
	Code          string       `json:"code" doc:"Código estable. Cada cliente lo traduce a su mensaje." example:"invalid_credentials"`
	CorrelationID uuid.UUID    `json:"correlation_id" doc:"Identifica la petición en los logs y en la auditoría."`
	Fields        []fieldError `json:"fields,omitempty" doc:"Campos con un formato no válido."`
}

type fieldError struct {
	Location string `json:"location" example:"body.username"`
	Message  string `json:"message"`
}

func (e *apiError) Error() string  { return e.Code }
func (e *apiError) GetStatus() int { return e.Status }

// Huma crea con estas funciones todos sus errores, incluido el 500 de un handler que devuelve un error cualquiera.
func init() {
	huma.NewError = func(status int, _ string, errs ...error) huma.StatusError {
		return newAPIError(context.Background(), status, errs)
	}
	huma.NewErrorWithContext = func(ctx huma.Context, status int, _ string, errs ...error) huma.StatusError {
		return newAPIError(ctx.Context(), status, errs)
	}
}

func newAPIError(ctx context.Context, status int, errs []error) *apiError {
	e := &apiError{Status: status, CorrelationID: correlation.ID(ctx)}
	if status == http.StatusInternalServerError {
		cause := errors.Join(errs...)
		for _, t := range translations {
			if errors.Is(cause, t.err) {
				e.Status, e.Code = t.status, t.code
				return e
			}
		}
		slog.ErrorContext(ctx, "petición fallida", "error", cause, "correlation_id", e.CorrelationID)
		e.Code = "internal_error"
		return e
	}
	e.Code = strings.ReplaceAll(strings.ToLower(http.StatusText(status)), " ", "_")
	for _, err := range errs {
		// Sin el valor recibido: podría ser una clave.
		if d, ok := errors.AsType[*huma.ErrorDetail](err); ok {
			e.Fields = append(e.Fields, fieldError{Location: d.Location, Message: d.Message})
		}
	}
	return e
}

// writeError responde fuera de Huma.
func writeError(w http.ResponseWriter, r *http.Request, status int, errs ...error) {
	e := newAPIError(r.Context(), status, errs)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(e)
}

// unmatched da el formato común al 404 y al 405 de mux, que responde en texto.
func unmatched(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		status := statusOnly{ResponseWriter: w}
		handler.ServeHTTP(&status, r)
		writeError(w, r, status.code)
	})
}

// statusOnly retiene el estado y descarta el cuerpo.
type statusOnly struct {
	http.ResponseWriter
	code int
}

func (s *statusOnly) WriteHeader(code int)        { s.code = code }
func (s *statusOnly) Write(b []byte) (int, error) { return len(b), nil }

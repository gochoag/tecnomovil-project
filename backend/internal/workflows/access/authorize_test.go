package access

import (
	"errors"
	"testing"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

// Un identificador de sucursal que se quedó en 0 por descuido no puede dar permiso.
func TestAuthorizeBranch(t *testing.T) {
	reachable := []Branch{{id: 7, Permissions: []string{EditCatalog}}}
	for _, tt := range []struct {
		name     string
		branchID int64
		want     error
	}{
		{"su sucursal", 7, nil},
		{"cualquiera", anyBranch, nil},
		{"ninguna", 0, ErrForbidden},
		{"otra", 8, ErrOutOfReach},
	} {
		if err := authorize(identity.Person{}, reachable, EditCatalog, tt.branchID); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, se esperaba %v", tt.name, err, tt.want)
		}
	}
}

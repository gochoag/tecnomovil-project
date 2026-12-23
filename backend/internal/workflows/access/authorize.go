package access

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

var (
	ErrForbidden = errors.New("la persona no puede hacer eso")
	// ErrOutOfReach se responde como lo que no existe.
	ErrOutOfReach = errors.New("está fuera de las sucursales de la persona")
)

// Las acciones que el programa autoriza. La que no está en la tabla permissions es solo de la dueña o el dueño.
const (
	createBranch       = "branch.create"
	updateBranch       = "branch.update"
	listBranches       = "branch.list"
	authorizeDevice    = "device.authorize"
	moveDevice         = "device.move"
	revokeDevice       = "device.revoke"
	listEmployees      = "employee.list"
	createEmployee     = "employee.create"
	updateEmployee     = "employee.update"
	deactivateEmployee = "employee.deactivate"
	reactivateEmployee = "employee.reactivate"
	assignEmployee     = "employee.assign"
	unassignEmployee   = "employee.unassign"
	resetPassword      = "password.reset"
	listSessions       = "session.list"
	revokeSession      = "session.revoke"
	revokeSessions     = "session.revoke_all"
	listRoles          = "role.list"
	createRole         = "role.create"
	updateRole         = "role.update"
	// EditCatalog: registrar y corregir categorías, marcas, productos y presentaciones.
	EditCatalog = "catalog.edit"
)

// Branch es una sucursal donde trabaja la persona, con lo que puede hacer ahí.
// Role está vacío para la dueña o el dueño, que puede todo.
type Branch struct {
	id          int64
	PublicID    uuid.UUID
	Name        string
	Role        string
	Permissions []string
}

// Branches devuelve las sucursales activas que alcanza la persona.
func (s *Service) Branches(ctx context.Context, person identity.Person) ([]Branch, error) {
	all, err := s.branches.List(ctx)
	if err != nil {
		return nil, err
	}
	assigned := map[int64]identity.Assignment{}
	var everything []string
	if person.IsOwner {
		everything, err = s.identity.Permissions(ctx)
	} else {
		var assignments []identity.Assignment
		assignments, err = s.identity.Assignments(ctx, person.EmployeeID)
		for _, a := range assignments {
			assigned[a.BranchID] = a
		}
	}
	if err != nil {
		return nil, err
	}
	reachable := []Branch{}
	for _, b := range all {
		job, works := assigned[b.ID]
		if person.IsOwner {
			job, works = identity.Assignment{Permissions: everything}, true
		}
		if b.IsActive && works {
			reachable = append(reachable, Branch{id: b.ID, PublicID: b.PublicID, Name: b.Name, Role: job.RoleName, Permissions: job.Permissions})
		}
	}
	return reachable, nil
}

// anyBranch no es el 0 para que un identificador olvidado no dé permiso.
const anyBranch = -1

// authorize es el único lugar que decide si una persona puede hacer algo en una sucursal: ErrForbidden si trabaja ahí
// sin ese permiso y ErrOutOfReach si no trabaja ahí. branchID 0 es una acción que no es de ninguna sucursal, solo de la
// dueña o el dueño; con anyBranch basta tener el permiso en una.
func authorize(person identity.Person, reachable []Branch, action string, branchID int64) error {
	if person.IsOwner {
		return nil
	}
	for _, b := range reachable {
		if (branchID == anyBranch || b.id == branchID) && slices.Contains(b.Permissions, action) {
			return nil
		}
	}
	if branchID <= 0 || worksAt(reachable, branchID) {
		return ErrForbidden
	}
	return ErrOutOfReach
}

// authorizeRead comprueba el permiso para ver algo que no es de ninguna sucursal y anota el rechazo.
func (s *Service) authorizeRead(ctx context.Context, person identity.Person, entry audit.Entry) error {
	if err := authorize(person, nil, entry.Action, 0); err != nil {
		return s.deny(ctx, entry, "forbidden", err)
	}
	return nil
}

func worksAt(reachable []Branch, branchID int64) bool {
	return slices.ContainsFunc(reachable, func(b Branch) bool { return b.id == branchID })
}

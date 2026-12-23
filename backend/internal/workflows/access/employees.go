package access

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/audit"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
)

// ErrOwnAccount: darse de baja lo hace otra dueña u otro dueño, así siempre queda alguien al mando. La clave propia se
// cambia escribiendo la actual.
var ErrOwnAccount = errors.New("eso no se hace con la cuenta propia")

// Employee es una persona con sus puestos y el identificador público de cada sucursal.
type Employee struct {
	identity.Employee
	Jobs []Job
}

// Job es el puesto de una persona en una sucursal.
type Job struct {
	BranchPublicID, RolePublicID uuid.UUID
}

// Employees devuelve a todas las personas, también las que están de baja.
func (s *Service) Employees(ctx context.Context, session identity.Session) ([]Employee, error) {
	if err := s.authorizeRead(ctx, session.Person, by(session, listEmployees, "employee")); err != nil {
		return nil, err
	}
	list, err := s.identity.Employees(ctx)
	if err != nil {
		return nil, err
	}
	branchIDs, err := s.branchIDs(ctx)
	if err != nil {
		return nil, err
	}
	employees := make([]Employee, len(list))
	for i, e := range list {
		employees[i] = Employee{Employee: e, Jobs: make([]Job, len(e.Jobs))}
		for j, job := range e.Jobs {
			employees[i].Jobs[j] = Job{BranchPublicID: branchIDs[job.BranchID], RolePublicID: job.RolePublicID}
		}
	}
	return employees, nil
}

// CreateEmployee registra a una persona sin puestos. Devuelve su identificador y su clave temporal, que solo existe aquí.
func (s *Service) CreateEmployee(ctx context.Context, session identity.Session, profile identity.Profile) (uuid.UUID, string, error) {
	password, hash, err := identity.NewTemporaryPassword(ctx)
	if err != nil {
		return uuid.Nil, "", err
	}
	var id uuid.UUID
	err = s.change(ctx, by(session, createEmployee, "employee"), func(s *Service, e *audit.Entry) error {
		if err := authorize(session.Person, nil, e.Action, 0); err != nil {
			return err
		}
		profile, err := profile.Normalize()
		if err != nil {
			return err
		}
		id, err = s.identity.CreateEmployee(ctx, profile, hash)
		e.EntityID, e.Changes = id, profile
		return err
	})
	return id, password, err
}

// UpdateEmployee corrige el nombre, el usuario o el correo de una persona.
func (s *Service) UpdateEmployee(ctx context.Context, session identity.Session, id uuid.UUID, c identity.ProfileChange) error {
	return s.changeEmployee(ctx, session, updateEmployee, id, func(s *Service, e *audit.Entry, employee identity.Employee) (err error) {
		e.Changes, err = s.identity.UpdateProfile(ctx, employee, c)
		return err
	})
}

// DeactivateEmployee da de baja a otra persona y cierra sus sesiones.
func (s *Service) DeactivateEmployee(ctx context.Context, session identity.Session, id uuid.UUID) error {
	return s.changeEmployee(ctx, session, deactivateEmployee, id, func(s *Service, _ *audit.Entry, employee identity.Employee) error {
		if employee.EmployeeID == session.EmployeeID {
			return ErrOwnAccount
		}
		return s.identity.Deactivate(ctx, employee)
	})
}

// ReactivateEmployee vuelve a dar acceso a una persona con los puestos que tenía. Devuelve su clave temporal: la
// anterior pudo quedar anotada en algún lado.
func (s *Service) ReactivateEmployee(ctx context.Context, session identity.Session, id uuid.UUID) (string, error) {
	password, hash, err := identity.NewTemporaryPassword(ctx)
	if err != nil {
		return "", err
	}
	return password, s.changeEmployee(ctx, session, reactivateEmployee, id, func(s *Service, _ *audit.Entry, employee identity.Employee) error {
		return s.identity.Reactivate(ctx, employee, hash)
	})
}

// ResetEmployeePassword da una clave temporal a otra persona y cierra sus sesiones.
func (s *Service) ResetEmployeePassword(ctx context.Context, session identity.Session, id uuid.UUID) (string, error) {
	password, hash, err := identity.NewTemporaryPassword(ctx)
	if err != nil {
		return "", err
	}
	return password, s.changeEmployee(ctx, session, resetPassword, id, func(s *Service, _ *audit.Entry, employee identity.Employee) error {
		if employee.EmployeeID == session.EmployeeID {
			return ErrOwnAccount
		}
		if !employee.IsActive {
			return identity.ErrEmployeeStatus
		}
		_, err := s.identity.SetTemporaryPassword(ctx, employee.Username, hash)
		return err
	})
}

// AssignEmployee da a una persona un puesto en una sucursal, en lugar del que tenía ahí.
func (s *Service) AssignEmployee(ctx context.Context, session identity.Session, id, branchID, roleID uuid.UUID) error {
	return s.changeEmployee(ctx, session, assignEmployee, id, func(s *Service, e *audit.Entry, employee identity.Employee) error {
		branch, err := s.branches.Find(ctx, branchID)
		if err != nil {
			return err
		}
		e.BranchID, e.Changes = branch.ID, map[string]uuid.UUID{"role_id": roleID}
		return s.identity.Assign(ctx, employee, branch.ID, roleID)
	})
}

// UnassignEmployee quita a una persona su puesto en una sucursal. Su sesión en los equipos de ahí deja de servir.
func (s *Service) UnassignEmployee(ctx context.Context, session identity.Session, id, branchID uuid.UUID) error {
	return s.changeEmployee(ctx, session, unassignEmployee, id, func(s *Service, e *audit.Entry, employee identity.Employee) error {
		branch, err := s.branches.Find(ctx, branchID)
		if err != nil {
			return err
		}
		e.BranchID = branch.ID
		return s.identity.Unassign(ctx, employee, branch.ID)
	})
}

// EmployeeSession es una sesión abierta de una persona. Device es nulo en la web.
type EmployeeSession struct {
	identity.ActiveSession
	Device *Device
}

// EmployeeSessions devuelve las sesiones abiertas de una persona.
func (s *Service) EmployeeSessions(ctx context.Context, session identity.Session, id uuid.UUID) ([]EmployeeSession, error) {
	entry := by(session, listSessions, "employee")
	entry.EntityID = id
	if err := s.authorizeRead(ctx, session.Person, entry); err != nil {
		return nil, err
	}
	active, err := s.identity.ActiveSessions(ctx, id)
	if err != nil {
		return nil, err
	}
	all, err := s.branches.Devices(ctx)
	if err != nil {
		return nil, err
	}
	devices, err := s.withBranch(ctx, all...)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*Device, len(devices))
	for i := range devices {
		byID[devices[i].ID] = &devices[i]
	}
	sessions := make([]EmployeeSession, len(active))
	for i, a := range active {
		sessions[i] = EmployeeSession{ActiveSession: a, Device: byID[a.DeviceID]}
	}
	return sessions, nil
}

// CloseEmployeeSession cierra una sesión de una persona.
func (s *Service) CloseEmployeeSession(ctx context.Context, session identity.Session, id, sessionID uuid.UUID) error {
	return s.changeEmployee(ctx, session, revokeSession, id, func(s *Service, e *audit.Entry, employee identity.Employee) error {
		e.EntityType, e.EntityID = "session", sessionID
		return s.identity.CloseEmployeeSession(ctx, employee, sessionID)
	})
}

// CloseEmployeeSessions cierra todas las sesiones de una persona, menos la que se está usando si son las propias.
func (s *Service) CloseEmployeeSessions(ctx context.Context, session identity.Session, id uuid.UUID) error {
	return s.changeEmployee(ctx, session, revokeSessions, id, func(s *Service, _ *audit.Entry, employee identity.Employee) error {
		return s.identity.CloseEmployeeSessions(ctx, employee, session.ID)
	})
}

// changeEmployee comprueba el permiso, retiene a la persona y ejecuta el cambio.
func (s *Service) changeEmployee(ctx context.Context, session identity.Session, action string, id uuid.UUID, fn func(*Service, *audit.Entry, identity.Employee) error) error {
	return s.change(ctx, by(session, action, "employee"), func(s *Service, e *audit.Entry) error {
		e.EntityID = id
		if err := authorize(session.Person, nil, action, 0); err != nil {
			return err
		}
		employee, err := s.identity.LockEmployee(ctx, session.Person, id)
		if err != nil {
			return err
		}
		return fn(s, e, employee)
	})
}

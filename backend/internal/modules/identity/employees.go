package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity/internal/store"
)

var (
	ErrEmployeeStatus = errors.New("la persona ya está de baja o ya está activa")
	ErrOwnerJob       = errors.New("la dueña o el dueño no recibe puestos: ya puede todo")
)

// Employee es una persona registrada, también si está de baja.
type Employee struct {
	Person
	Profile
	IsActive bool
	Jobs     []Job
}

// Job es el puesto de una persona en una sucursal.
type Job struct {
	BranchID     int64
	RolePublicID uuid.UUID
}

func newEmployee(row store.ListEmployeesRow) Employee {
	e := Employee{
		Person:   Person{EmployeeID: row.ID, EmployeePublicID: row.PublicID, IsOwner: row.IsOwner},
		Profile:  Profile{FullName: row.FullName, Username: row.Username},
		IsActive: row.IsActive,
	}
	if row.Email != nil {
		e.Email = *row.Email
	}
	return e
}

// Employees devuelve a todas las personas por nombre, con sus puestos.
func (s *Service) Employees(ctx context.Context) ([]Employee, error) {
	rows, err := s.queries.ListEmployees(ctx)
	if err != nil {
		return nil, err
	}
	jobs, err := s.queries.ListJobs(ctx)
	if err != nil {
		return nil, err
	}
	jobsOf := map[int64][]Job{}
	for _, j := range jobs {
		jobsOf[j.EmployeeID] = append(jobsOf[j.EmployeeID], Job{BranchID: j.BranchID, RolePublicID: j.RolePublicID})
	}
	employees := make([]Employee, len(rows))
	for i, row := range rows {
		employees[i] = newEmployee(row)
		employees[i].Jobs = jobsOf[row.ID]
	}
	return employees, nil
}

// CreateOwner registra a una dueña o un dueño y devuelve su identificador público.
func (s *Service) CreateOwner(ctx context.Context, p Profile, password Hash) (uuid.UUID, error) {
	return s.insertEmployee(ctx, p, store.InsertEmployeeParams{PasswordHash: string(password), IsOwner: true})
}

// CreateEmployee registra a una persona sin puestos, con una clave que vence en 24 horas.
func (s *Service) CreateEmployee(ctx context.Context, p Profile, temporaryPassword Hash) (uuid.UUID, error) {
	hours := int32(temporaryPasswordHours)
	return s.insertEmployee(ctx, p, store.InsertEmployeeParams{PasswordHash: string(temporaryPassword), ValidHours: &hours})
}

func (s *Service) insertEmployee(ctx context.Context, p Profile, params store.InsertEmployeeParams) (uuid.UUID, error) {
	p, err := p.Normalize()
	if err != nil {
		return uuid.Nil, err
	}
	params.FullName, params.Username, params.Email = p.FullName, p.Username, p.optionalEmail()
	id, err := s.queries.InsertEmployee(ctx, params)
	return id, profileTaken(err)
}

func (p Profile) optionalEmail() *string {
	if p.Email == "" {
		return nil
	}
	return &p.Email
}

func profileTaken(err error) error {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pgErr.ConstraintName {
		case "employees_username_key":
			return ErrUsernameTaken
		case "employees_email_uidx":
			return ErrEmailTaken
		}
	}
	return err
}

// LockEmployee devuelve a una persona, sin sus puestos, y la retiene junto con quien la va a cambiar hasta el fin de
// la transacción. Da ErrNoSession si a quien la cambia lo dieron de baja mientras esperaba.
func (s *Service) LockEmployee(ctx context.Context, actor Person, id uuid.UUID) (Employee, error) {
	rows, err := s.queries.LockEmployees(ctx, store.LockEmployeesParams{ActorID: actor.EmployeeID, PublicID: id})
	if err != nil {
		return Employee{}, err
	}
	target, err := Employee{}, ErrNotFound
	for _, row := range rows {
		if row.ID == actor.EmployeeID && !row.IsActive {
			return Employee{}, ErrNoSession
		}
		if row.PublicID == id {
			target, err = newEmployee(store.ListEmployeesRow(row)), nil
		}
	}
	return target, err
}

// ProfileChange son los datos que cambian de una persona. Lo nulo queda igual y un correo vacío lo quita.
type ProfileChange struct {
	FullName *string `json:"full_name,omitempty"`
	Username *string `json:"username,omitempty"`
	Email    *string `json:"email,omitempty"`
}

// UpdateProfile corrige los datos de una persona ya retenida con LockEmployee. Devuelve lo que guardó.
func (s *Service) UpdateProfile(ctx context.Context, e Employee, c ProfileChange) (ProfileChange, error) {
	p := e.Profile
	for _, f := range []struct {
		change **string
		value  *string
	}{{&c.FullName, &p.FullName}, {&c.Username, &p.Username}, {&c.Email, &p.Email}} {
		if *f.change != nil {
			// c apunta a p: lo que devuelve queda normalizado.
			*f.value, *f.change = **f.change, f.value
		}
	}
	p, err := p.Normalize()
	if err != nil {
		return c, err
	}
	return c, profileTaken(s.queries.UpdateProfile(ctx, store.UpdateProfileParams{
		ID: e.EmployeeID, FullName: p.FullName, Username: p.Username, Email: p.optionalEmail(),
	}))
}

// Deactivate da de baja a una persona ya retenida con LockEmployee y cierra sus sesiones. Conserva sus puestos.
func (s *Service) Deactivate(ctx context.Context, e Employee) error {
	if !e.IsActive {
		return ErrEmployeeStatus
	}
	if err := s.queries.SetEmployeeActive(ctx, store.SetEmployeeActiveParams{ID: e.EmployeeID, IsActive: false}); err != nil {
		return err
	}
	return s.CloseEmployeeSessions(ctx, e, 0)
}

// Reactivate vuelve a dar acceso a una persona ya retenida con LockEmployee, con una clave que vence en 24 horas.
func (s *Service) Reactivate(ctx context.Context, e Employee, temporaryPassword Hash) error {
	if e.IsActive {
		return ErrEmployeeStatus
	}
	if err := s.queries.SetEmployeeActive(ctx, store.SetEmployeeActiveParams{ID: e.EmployeeID, IsActive: true}); err != nil {
		return err
	}
	_, err := s.SetTemporaryPassword(ctx, e.Username, temporaryPassword)
	return err
}

// Assign da a una persona ya retenida con LockEmployee un puesto en una sucursal, en lugar del que tenía ahí.
func (s *Service) Assign(ctx context.Context, e Employee, branchID int64, roleID uuid.UUID) error {
	if e.IsOwner {
		return ErrOwnerJob
	}
	role, err := s.queries.LockRoleToAssign(ctx, roleID)
	if err != nil {
		return found(err)
	}
	if !role.IsActive {
		return ErrRoleInactive
	}
	return s.queries.SaveJob(ctx, store.SaveJobParams{EmployeeID: e.EmployeeID, BranchID: branchID, RoleID: role.ID})
}

// Unassign quita a una persona su puesto en una sucursal.
func (s *Service) Unassign(ctx context.Context, e Employee, branchID int64) error {
	rows, err := s.queries.DeleteJob(ctx, store.DeleteJobParams{EmployeeID: e.EmployeeID, BranchID: branchID})
	if err == nil && rows == 0 {
		return ErrNotFound
	}
	return err
}

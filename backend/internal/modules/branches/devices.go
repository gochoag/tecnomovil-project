package branches

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/branches/internal/store"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/token"
)

var (
	ErrDevicePending = errors.New("el equipo espera autorización")
	// ErrDeviceRevoked también es la respuesta a una credencial que no existe: en los dos casos se registra como nuevo.
	ErrDeviceRevoked = errors.New("el equipo no está autorizado")
	ErrDeviceStatus  = errors.New("el equipo está en otro estado")
)

// Los valores de devices_platform_check y devices_status_check.
const (
	Android = "android"

	DevicePending = "pending"
	DeviceActive  = "active"
	DeviceRevoked = "revoked"
)

// Device es un equipo del POS. ID relaciona módulos y nunca sale de la API.
type Device struct {
	ID         int64
	PublicID   uuid.UUID
	BranchID   int64
	Code       string
	Name       string
	Platform   string
	Status     string
	LastSeenAt *time.Time
}

func newDevice(row store.Device) Device {
	d := Device{
		ID: row.ID, PublicID: row.PublicID, BranchID: row.BranchID,
		Code: row.Code, Name: row.Name, Platform: row.Platform, Status: row.Status,
	}
	if row.LastSeenAt.Valid {
		d.LastSeenAt = &row.LastSeenAt.Time
	}
	return d
}

// EnrollDevice registra un equipo en espera. Devuelve su identificador público y su credencial, que solo existe aquí.
func (s *Service) EnrollDevice(ctx context.Context, branchID int64, name, platform string) (uuid.UUID, string, error) {
	name, err := NormalizeName(name)
	if err != nil {
		return uuid.Nil, "", err
	}
	if err := s.queries.LockDeviceCodes(ctx); err != nil {
		return uuid.Nil, "", err
	}
	credential, hash := token.New()
	id, err := s.queries.InsertDevice(ctx, store.InsertDeviceParams{
		BranchID: branchID, Name: name, Platform: platform, CredentialHash: hash,
	})
	return id, credential, err
}

// Devices devuelve todos los equipos, también los bloqueados.
func (s *Service) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.queries.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	devices := make([]Device, len(rows))
	for i, row := range rows {
		devices[i] = newDevice(row)
	}
	return devices, nil
}

// Device devuelve un equipo por su ID interno.
func (s *Service) Device(ctx context.Context, id int64) (Device, error) {
	row, err := s.queries.FindDevice(ctx, id)
	return newDevice(row), found(err)
}

// AuthorizedDevice devuelve el equipo activo de una credencial.
func (s *Service) AuthorizedDevice(ctx context.Context, credential string) (Device, error) {
	row, err := s.queries.FindDeviceByCredential(ctx, token.Hash(credential))
	switch {
	case errors.Is(err, pgx.ErrNoRows) || err == nil && row.Status == DeviceRevoked:
		return Device{}, ErrDeviceRevoked
	case err == nil && row.Status == DevicePending:
		return Device{}, ErrDevicePending
	}
	return newDevice(row), err
}

// UseDevice anota que el equipo se usa, lo retiene hasta el fin de la transacción y devuelve su sucursal.
func (s *Service) UseDevice(ctx context.Context, id int64) (int64, error) {
	branchID, err := s.queries.UseDevice(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrDeviceRevoked
	}
	return branchID, err
}

// LockDevice devuelve un equipo y lo retiene hasta el fin de la transacción que lo va a cambiar.
func (s *Service) LockDevice(ctx context.Context, id uuid.UUID) (Device, error) {
	row, err := s.queries.LockDevice(ctx, id)
	return newDevice(row), found(err)
}

// AuthorizeDevice activa en una sucursal un equipo en espera, ya retenido con LockDevice.
func (s *Service) AuthorizeDevice(ctx context.Context, d Device, branchID int64) error {
	if d.Status != DevicePending {
		return ErrDeviceStatus
	}
	return s.queries.UpdateDevice(ctx, store.UpdateDeviceParams{ID: d.ID, Status: DeviceActive, BranchID: branchID})
}

// MoveDevice cambia de sucursal un equipo activo, ya retenido con LockDevice.
func (s *Service) MoveDevice(ctx context.Context, d Device, branchID int64) error {
	if d.Status != DeviceActive {
		return ErrDeviceStatus
	}
	return s.queries.UpdateDevice(ctx, store.UpdateDeviceParams{ID: d.ID, Status: DeviceActive, BranchID: branchID})
}

// RevokeDevice bloquea para siempre un equipo ya retenido con LockDevice. Quien llama cierra sus sesiones.
func (s *Service) RevokeDevice(ctx context.Context, d Device) error {
	if d.Status == DeviceRevoked {
		return ErrDeviceStatus
	}
	return s.queries.UpdateDevice(ctx, store.UpdateDeviceParams{ID: d.ID, Status: DeviceRevoked, BranchID: d.BranchID})
}

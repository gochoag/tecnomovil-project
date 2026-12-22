package branches

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

type fixture struct {
	*Service
	t             *testing.T
	tx            pgx.Tx
	centro, norte Branch
}

func setup(t *testing.T) fixture {
	t.Helper()
	tx := dbtest.Begin(t)
	f := fixture{Service: New(nil).Bind(tx), t: t, tx: tx}
	var err error
	if f.centro, err = f.Create(t.Context(), "Prueba Centro"); err != nil {
		t.Fatal(err)
	}
	if f.norte, err = f.Create(t.Context(), "Prueba Norte"); err != nil {
		t.Fatal(err)
	}
	return f
}

// enroll registra un celular en Centro y lo deja en el estado indicado.
func (f fixture) enroll(status string) (Device, string) {
	f.t.Helper()
	id, credential, err := f.EnrollDevice(f.t.Context(), f.centro.ID, " Celular  de Luis ", Android)
	if err != nil {
		f.t.Fatal(err)
	}
	if status != DevicePending {
		if _, err := f.tx.Exec(f.t.Context(), "UPDATE devices SET status = $2 WHERE public_id = $1", id, status); err != nil {
			f.t.Fatal(err)
		}
	}
	return f.lock(id), credential
}

func (f fixture) lock(id uuid.UUID) Device {
	f.t.Helper()
	device, err := f.LockDevice(f.t.Context(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return device
}

func TestEnrollDevice(t *testing.T) {
	f := setup(t)
	first, credential := f.enroll(DevicePending)
	if first.Name != "Celular de Luis" || first.Platform != Android || first.Status != DevicePending ||
		first.BranchID != f.centro.ID || first.LastSeenAt != nil || first.PublicID.Version() != 4 {
		t.Errorf("equipo nuevo = %+v", first)
	}
	var isHashed bool
	if err := f.tx.QueryRow(t.Context(), "SELECT credential_hash = sha256(convert_to($2, 'UTF8')) FROM devices WHERE id = $1", first.ID, credential).Scan(&isHashed); err != nil || !isHashed {
		t.Errorf("la base no guarda la huella SHA-256 de la credencial: %v, %v", isHashed, err)
	}

	number := func(d Device) int {
		t.Helper()
		n, err := strconv.Atoi(strings.TrimPrefix(d.Code, "P"))
		if err != nil || d.Code[0] != 'P' {
			t.Fatalf("código %q, se esperaba P y un número", d.Code)
		}
		return n
	}
	// El de un equipo bloqueado no se reutiliza: sus recibos lo llevan.
	if err := f.RevokeDevice(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	second, other := f.enroll(DevicePending)
	if number(second) != number(first)+1 || other == credential || len(credential) != 26 {
		t.Errorf("códigos %s y %s, credenciales %q y %q", first.Code, second.Code, credential, other)
	}
	id, _, err := f.EnrollDevice(t.Context(), f.norte.ID, "Caja", "windows")
	if err != nil {
		t.Fatal(err)
	}
	if pc := f.lock(id); pc.Name != "Caja" || pc.Platform != "windows" || pc.BranchID != f.norte.ID {
		t.Errorf("PC nueva = %+v", pc)
	}
	// Se ordenan como números: después de P9 va P10, y un código puesto a mano no estorba.
	if _, err := f.tx.Exec(t.Context(), "UPDATE devices SET code = CASE id WHEN $1 THEN 'P99998' ELSE 'PZ1' END WHERE id IN ($1, $2)", first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if third, _ := f.enroll(DevicePending); third.Code != "P99999" {
		t.Errorf("después de P99998 dio %s", third.Code)
	}
}

func TestAuthorizedDevice(t *testing.T) {
	for status, want := range map[string]error{DevicePending: ErrDevicePending, DeviceActive: nil, DeviceRevoked: ErrDeviceRevoked} {
		t.Run(status, func(t *testing.T) {
			f := setup(t)
			device, credential := f.enroll(status)
			got, err := f.AuthorizedDevice(t.Context(), credential)
			if !errors.Is(err, want) || err == nil && got != device || err != nil && got != (Device{}) {
				t.Errorf("%+v, %v; se esperaba %v", got, err, want)
			}
			branchID, err := f.UseDevice(t.Context(), device.ID)
			used := f.lock(device.PublicID).LastSeenAt != nil
			if status == DeviceActive {
				if err != nil || branchID != f.centro.ID || !used {
					t.Errorf("usarlo: sucursal %d, %v, anotado %v", branchID, err, used)
				}
			} else if !errors.Is(err, ErrDeviceRevoked) || used {
				t.Errorf("usarlo: %v, anotado %v", err, used)
			}
			for _, unknown := range []string{"", "x", strings.ToLower(credential)} {
				if _, err := f.AuthorizedDevice(t.Context(), unknown); !errors.Is(err, ErrDeviceRevoked) {
					t.Errorf("credencial %q: %v", unknown, err)
				}
			}
		})
	}
}

// Cada acción contra cada estado.
func TestDeviceStatus(t *testing.T) {
	for _, tt := range []struct {
		name string
		do   func(fixture, Device) error
		// Estado y sucursal que deja según el que tenía. Lo que falta es un conflicto que no cambia nada.
		want map[string]string
	}{
		{"autorizar en Norte", func(f fixture, d Device) error { return f.AuthorizeDevice(t.Context(), d, f.norte.ID) },
			map[string]string{DevicePending: "active Norte"}},
		{"mover a Norte", func(f fixture, d Device) error { return f.MoveDevice(t.Context(), d, f.norte.ID) },
			map[string]string{DeviceActive: "active Norte"}},
		{"bloquear", func(f fixture, d Device) error { return f.RevokeDevice(t.Context(), d) },
			map[string]string{DevicePending: "revoked Centro", DeviceActive: "revoked Centro"}},
	} {
		for _, status := range []string{DevicePending, DeviceActive, DeviceRevoked} {
			t.Run(tt.name+" uno "+status, func(t *testing.T) {
				f := setup(t)
				other, _ := f.enroll(status)
				device, _ := f.enroll(status)
				want, wantErr := tt.want[status], error(nil)
				if want == "" {
					want, wantErr = status+" Centro", ErrDeviceStatus
				}
				if err := tt.do(f, device); !errors.Is(err, wantErr) {
					t.Errorf("error = %v, se esperaba %v", err, wantErr)
				}
				after := f.lock(device.PublicID)
				branch := map[int64]string{f.centro.ID: "Centro", f.norte.ID: "Norte"}[after.BranchID]
				if got := after.Status + " " + branch; got != want {
					t.Errorf("quedó %q, se esperaba %q", got, want)
				}
				if untouched := f.lock(other.PublicID); untouched != other {
					t.Errorf("cambió otro equipo: %+v, antes %+v", untouched, other)
				}
			})
		}
	}
}

func TestDevicesList(t *testing.T) {
	f := setup(t)
	want := map[int64]Device{}
	for _, status := range []string{DevicePending, DeviceActive, DeviceRevoked} {
		device, _ := f.enroll(status)
		want[device.ID] = device
	}
	list, err := f.Devices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if w, mine := want[d.ID]; mine && w == d {
			delete(want, d.ID)
		}
	}
	if len(want) != 0 {
		t.Errorf("faltan o son distintos: %+v", want)
	}
	if _, err := f.LockDevice(t.Context(), uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("LockDevice de uno que no existe: %v", err)
	}
	if _, err := f.Device(t.Context(), -1); !errors.Is(err, ErrNotFound) {
		t.Errorf("Device de uno que no existe: %v", err)
	}
}

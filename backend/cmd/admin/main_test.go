package main

import (
	"bufio"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

// session ejecuta el comando con lo que escribiría la persona y devuelve lo que ve en la consola.
func session(t *testing.T, svc *access.Service, typed string, secrets []string, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	c := console{in: bufio.NewReader(strings.NewReader(typed)), out: &out, secret: func() (string, error) {
		if len(secrets) == 0 {
			return "", io.EOF
		}
		secret := secrets[0]
		secrets = secrets[1:]
		return secret, nil
	}}
	err := c.run(t.Context(), svc, args)
	if len(secrets) > 0 {
		t.Errorf("no pidió %d claves", len(secrets))
	}
	return out.String(), err
}

func TestCreateOwner(t *testing.T) {
	const password = "la-clave-de-rosa"
	tx := dbtest.Begin(t)
	svc := access.New(nil).Bind(tx)
	if err := svc.CreateOwner(t.Context(), identity.Profile{FullName: "Eva", Username: "admin.eva", Email: "admin.eva@tienda.example"}, password); err != nil {
		t.Fatal(err)
	}

	// Se equivoca en todo lo que puede corregir antes de acertar.
	var typed, want, secrets []string
	for _, form := range []struct {
		name, email, username string
		secrets               []string // vacío: el error sale antes de pedir la clave
		says                  string
	}{
		{" ", "", "admin.rosa", nil, identity.ErrInvalidName.Error()},
		{"Rosa Pérez", "", "admin rosa", nil, identity.ErrInvalidUsername.Error()},
		{"Rosa Pérez", "rosa", "admin.rosa", nil, identity.ErrInvalidEmail.Error()},
		{"Rosa Pérez", "", "admin.rosa", []string{password, "otra"}, errDifferentPasswords.Error()},
		{"Rosa Pérez", "", "admin.rosa", []string{"corta", "corta"}, identity.ErrWeakPassword.Error()},
		{"Rosa Pérez", "", "admin.eva", []string{password, password}, identity.ErrUsernameTaken.Error()},
		{"Rosa Pérez", "ADMIN.EVA@tienda.example", "admin.rosa", []string{password, password}, identity.ErrEmailTaken.Error()},
		{"Rosa Pérez", "admin.rosa@tienda.example", "Admin.Rosa", []string{password, password}, "Listo"},
	} {
		typed = append(typed, form.name+"\r\n"+form.email+"\r\n"+form.username+"\r\n")
		secrets = append(secrets, form.secrets...)
		want = append(want, form.says)
	}
	out, err := session(t, svc, strings.Join(typed, ""), secrets, "create-jefa")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, says := range want {
		if strings.Count(out, says) != 1 {
			t.Errorf("la consola debía mostrar una vez %q:\n%s", says, out)
		}
	}
	if strings.Contains(out, password) {
		t.Error("la consola muestra la clave")
	}
	var email string
	if err := tx.QueryRow(t.Context(), "SELECT email FROM employees WHERE username = 'admin.rosa'").Scan(&email); err != nil || email != "admin.rosa@tienda.example" {
		t.Errorf("correo guardado = %q, %v", email, err)
	}
	opened, err := svc.SignIn(t.Context(), "admin.rosa", password)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := svc.Session(t.Context(), opened.Token); err != nil || !s.IsOwner || s.FullName != "Rosa Pérez" || s.MustChangePassword {
		t.Errorf("sesión = %+v, %v", s, err)
	}
}

// Cortar la entrada termina el comando en lugar de repetir el formulario sin fin.
func TestCreateOwnerInterrupted(t *testing.T) {
	svc := access.New(nil).Bind(dbtest.Begin(t))
	if _, err := session(t, svc, "Rosa", nil, "create-jefa"); !errors.Is(err, io.EOF) {
		t.Errorf("sin más texto: %v", err)
	}
	if _, err := session(t, svc, "Rosa\n\nadmin.rosa\n", nil, "create-jefa"); !errors.Is(err, io.EOF) {
		t.Errorf("sin consola para la clave: %v", err)
	}
	if _, err := svc.ResetPassword(t.Context(), "admin.rosa"); !errors.Is(err, identity.ErrEmployeeNotFound) {
		t.Errorf("quedó registrada: %v", err)
	}
}

func TestResetPassword(t *testing.T) {
	svc := access.New(nil).Bind(dbtest.Begin(t))
	if err := svc.CreateOwner(t.Context(), identity.Profile{FullName: "Rosa", Username: "admin.rosa"}, "la-clave-de-rosa"); err != nil {
		t.Fatal(err)
	}
	out, err := session(t, svc, "", nil, "reset-password", "admin.rosa")
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`Clave temporal de admin\.rosa: (\S+)\n`).FindStringSubmatch(out)
	if match == nil {
		t.Fatalf("la consola no muestra la clave temporal:\n%s", out)
	}
	opened, err := svc.SignIn(t.Context(), "admin.rosa", match[1])
	if err != nil {
		t.Fatal(err)
	}
	if s, err := svc.Session(t.Context(), opened.Token); err != nil || !s.MustChangePassword {
		t.Errorf("sesión = %+v, %v; debe exigir el cambio de clave", s, err)
	}

	if out, err := session(t, svc, "", nil, "reset-password", "admin.nadie"); !errors.Is(err, identity.ErrEmployeeNotFound) || out != "" {
		t.Errorf("persona que no existe: %v\n%s", err, out)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"otra-cosa"}, {"reset-password"}, {"create-jefa", "rosa"}} {
		if _, err := session(t, nil, "", nil, args...); err == nil || !strings.Contains(err.Error(), "create-jefa") {
			t.Errorf("admin %q: %v, se esperaba la ayuda", args, err)
		}
	}
}

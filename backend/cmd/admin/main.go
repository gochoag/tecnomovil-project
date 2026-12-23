// Command admin reúne las tareas que solo se hacen desde el servidor, con una persona delante de la consola.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/gochoag/tecnomovil-project/backend/internal/bootstrap"
	"github.com/gochoag/tecnomovil-project/backend/internal/modules/identity"
	"github.com/gochoag/tecnomovil-project/backend/internal/workflows/access"
)

const usage = `Uso:
  admin create-jefa               registra a una dueña o un dueño
  admin reset-password <usuario>  le pone a una persona una clave temporal de 24 horas`

func main() {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, bootstrap.RequiredEnv("DATABASE_URL"))
	if err == nil {
		defer pool.Close()
		c := console{in: bufio.NewReader(os.Stdin), out: os.Stdout, secret: func() (string, error) {
			secret, err := term.ReadPassword(int(os.Stdin.Fd()))
			return string(secret), err
		}}
		err = c.run(ctx, access.New(pool), os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// console conversa con la persona. secret lee sin mostrar lo que escribe.
type console struct {
	in     *bufio.Reader
	out    io.Writer
	secret func() (string, error)
}

func (c console) run(ctx context.Context, svc *access.Service, args []string) error {
	switch {
	case len(args) == 1 && args[0] == "create-jefa":
		return c.createOwner(ctx, svc)
	case len(args) == 2 && args[0] == "reset-password":
		password, err := svc.ResetPassword(ctx, args[1])
		if err != nil {
			return err
		}
		fmt.Fprintf(c.out, "Clave temporal de %s: %s\nVence en 24 horas y hay que cambiarla al ingresar. Se cerraron sus sesiones.\n", args[1], password)
		return nil
	}
	return errors.New(usage)
}

// createOwner repite el formulario hasta que los datos sirven. Con Ctrl+C se sale sin guardar.
func (c console) createOwner(ctx context.Context, svc *access.Service) error {
	for {
		err := c.askOwner(ctx, svc)
		if err == nil {
			fmt.Fprintln(c.out, "Listo. Ya puede ingresar en la web.")
			return nil
		}
		if !isCorrectable(err) {
			return err
		}
		fmt.Fprintf(c.out, "\n%s. Intenta de nuevo.\n\n", err)
	}
}

var errDifferentPasswords = errors.New("las dos claves no son iguales")

// isCorrectable dice si basta con escribir otra cosa.
func isCorrectable(err error) bool {
	for _, target := range []error{
		errDifferentPasswords, identity.ErrInvalidName, identity.ErrInvalidUsername, identity.ErrInvalidEmail,
		identity.ErrUsernameTaken, identity.ErrEmailTaken, identity.ErrWeakPassword,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

func (c console) askOwner(ctx context.Context, svc *access.Service) error {
	var owner identity.Profile
	for _, field := range []struct {
		label string
		value *string
	}{
		{"Nombres y apellidos", &owner.FullName},
		{"Correo (opcional)", &owner.Email},
		{"Usuario", &owner.Username},
	} {
		fmt.Fprint(c.out, field.label+": ")
		line, err := c.in.ReadString('\n')
		if err != nil {
			return err
		}
		*field.value = strings.TrimRight(line, "\r\n")
	}
	owner, err := owner.Normalize()
	if err != nil {
		return err
	}
	var passwords [2]string
	for i, label := range []string{"Clave (10 caracteres o más)", "Repite la clave"} {
		fmt.Fprint(c.out, label+": ")
		passwords[i], err = c.secret()
		fmt.Fprintln(c.out)
		if err != nil {
			return fmt.Errorf("leer la clave en esta consola: %w", err)
		}
	}
	if passwords[0] != passwords[1] {
		return errDifferentPasswords
	}
	return svc.CreateOwner(ctx, owner, passwords[0])
}

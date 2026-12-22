package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const secret = "clave-que-doctor-no-debe-mostrar"

// repo crea un clon preparado: las versiones que fija el proyecto y todo lo que deja task setup.
func repo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for path, content := range map[string]string{
		"web/package.json":                   `{"packageManager": "pnpm@11.12.0", "engines": {"node": "^26.4"}}`,
		"pos/pubspec.yaml":                   "environment:\n  flutter: \">=3.41.6\"\n",
		"backend/.env":                       secret,
		"deploy/deploy-dev/.env":             secret,
		"backend/.bin/lefthook.exe":          "",
		"web/node_modules/.modules.yaml":     "",
		"pos/.dart_tool/package_config.json": "",
		".git/hooks/pre-push":                "call_lefthook run pre-push",
		".git/hooks/ajeno":                   "npm test",
	} {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestDoctor(t *testing.T) {
	type answer struct {
		out string
		err error
	}
	const (
		dockerVersion = "docker version --format {{.Server.Version}}"
		hookPath      = "git rev-parse --git-path hooks/pre-push"
		allReady      = "\nTodo listo.\n"
		notReady      = "\nArregla cada FALTA y repite task doctor.\n"
	)
	off := answer{err: errors.New("exit status 1")}
	missing := answer{err: &exec.Error{Name: "x", Err: exec.ErrNotFound}}
	setupMissing := func(what string) string {
		return "FALTA  Preparación  falta " + what + "\n       → task setup\n" + notReady
	}

	tests := []struct {
		name    string
		answers map[string]answer // sustituyen a las de un equipo listo
		remove  string
		want    string // el informe sin las líneas que están bien
	}{
		{name: "equipo listo", want: allReady},
		{name: "Node más nuevo de la misma versión mayor", answers: map[string]answer{"node --version": {out: "v26.10.0"}}, want: allReady},
		{name: "pnpm de otra versión menor", answers: map[string]answer{"pnpm --version": {out: "11.0.1"}}, want: allReady},
		{name: "Flutter posterior", answers: map[string]answer{"flutter --version": {out: "Flutter 3.50.4 • channel stable"}}, want: allReady},
		{
			name: "Node menor que el mínimo", answers: map[string]answer{"node --version": {out: "v26.3.9"}},
			want: "FALTA  Node         26.3.9\n       → instala la 26 (docs/inicio.md, sección 1)\n" + notReady,
		},
		{
			name: "Node de otra versión mayor", answers: map[string]answer{"node --version": {out: "v27.0.0"}},
			want: "FALTA  Node         27.0.0\n       → instala la 26 (docs/inicio.md, sección 1)\n" + notReady,
		},
		{
			name: "Node roto", answers: map[string]answer{"node --version": off},
			want: "FALTA  Node         no responde: exit status 1\n       → instala la 26 (docs/inicio.md, sección 1)\n" + notReady,
		},
		{
			name: "pnpm de otra versión mayor", answers: map[string]answer{"pnpm --version": {out: "10.30.0"}},
			want: "FALTA  pnpm         10.30.0\n       → instala la 11 (docs/inicio.md, sección 1)\n" + notReady,
		},
		{
			name: "Flutter anterior", answers: map[string]answer{"flutter --version": {out: "Flutter 3.9.9 • channel stable"}},
			want: "FALTA  Flutter      3.9.9\n       → instala la 3.41.6 o posterior (docs/inicio.md, sección 1)\n" + notReady,
		},
		{
			name: "Flutter sin instalar", answers: map[string]answer{"flutter --version": missing},
			want: "FALTA  Flutter      no está instalado\n       → instala la 3.41.6 o posterior (docs/inicio.md, sección 1)\n" + notReady,
		},
		{
			name: "Docker sin instalar", answers: map[string]answer{dockerVersion: missing},
			want: "FALTA  Docker       no está instalado\n       → instálalo (docs/inicio.md, sección 1)\n" + notReady,
		},
		{
			name: "Docker apagado", answers: map[string]answer{dockerVersion: off},
			want: "FALTA  Docker       no responde\n       → enciéndelo y repite task doctor\n" + notReady,
		},
		{
			name: "Docker sin compose", answers: map[string]answer{"docker compose version": off},
			want: "FALTA  Docker       falta Docker Compose v2\n       → instala el plugin compose (docs/inicio.md, sección 1)\n" + notReady,
		},
		{name: "sin .env de las consolas", remove: "backend/.env", want: setupMissing("backend/.env")},
		{name: "sin .env de task dev", remove: "deploy/deploy-dev/.env", want: setupMissing("deploy/deploy-dev/.env")},
		{name: "sin lefthook", remove: "backend/.bin", want: setupMissing("backend/.bin/lefthook")},
		{name: "sin dependencias de la web", remove: "web/node_modules", want: setupMissing("web/node_modules")},
		{name: "sin dependencias del POS", remove: "pos/.dart_tool", want: setupMissing("pos/.dart_tool/package_config.json")},
		{name: "sin hooks", remove: ".git/hooks", want: setupMissing("los hooks de git")},
		{name: "con un hook ajeno", answers: map[string]answer{hookPath: {out: ".git/hooks/ajeno"}}, want: setupMissing("los hooks de git")},
		{name: "hooks en una ruta absoluta", answers: map[string]answer{hookPath: {out: "ROOT/.git/hooks/pre-push"}}, want: allReady},
		{
			name:    "Python solo como python",
			answers: map[string]answer{"python3 --version": off, "python --version": {out: "Python 3.12.1"}},
			want:    allReady,
		},
		{
			name:    "sin Python 3 solo avisa",
			answers: map[string]answer{"python3 --version": off, "python --version": {out: "Python 2.7.18"}},
			want:    "aviso  Python 3     no está; solo lo usa la skill ui-ux-pro-max\n       → opcional (docs/inicio.md, sección 1)\n" + allReady,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := repo(t)
			if tt.remove != "" {
				if err := os.RemoveAll(filepath.Join(root, tt.remove)); err != nil {
					t.Fatal(err)
				}
			}
			ready := map[string]answer{
				"node --version":         {out: "v26.4.0"},
				"pnpm --version":         {out: "11.12.0"},
				"flutter --version":      {out: "Flutter 3.41.6 • channel stable\nTools • Dart 3.11.4"},
				dockerVersion:            {out: "29.6.1"},
				"docker compose version": {out: "Docker Compose version v5.5.1"},
				hookPath:                 {out: ".git/hooks/pre-push"},
				"python3 --version":      {out: "Python 3.12.1"},
			}
			var out strings.Builder
			exit := doctor(&out, root, func(dir, name string, args ...string) (string, error) {
				command := name + " " + strings.Join(args, " ")
				a, ok := tt.answers[command]
				if !ok {
					a, ok = ready[command]
				}
				if !ok {
					t.Errorf("comando inesperado: %s", command)
				}
				if dir != root {
					t.Errorf("%q se ejecutó en %s", command, dir)
				}
				return strings.Replace(a.out, "ROOT", root, 1), a.err
			})

			var got strings.Builder
			for line := range strings.Lines(out.String()) {
				if !strings.HasPrefix(line, "ok ") {
					got.WriteString(line)
				}
			}
			if got.String() != tt.want {
				t.Errorf("informe:\n%s\nse esperaba:\n%s", got.String(), tt.want)
			}
			wantExit := 0
			if strings.HasSuffix(tt.want, notReady) {
				wantExit = 1
			}
			if exit != wantExit {
				t.Errorf("salida = %d, se esperaba %d", exit, wantExit)
			}
			if strings.Contains(out.String(), secret) {
				t.Error("el informe muestra el contenido de un .env")
			}
		})
	}
}

func TestDoctorEquipoListo(t *testing.T) {
	var out strings.Builder
	report(&out, []result{{name: "Node", detail: "26.4.0"}, {name: "Docker", detail: "29.6.1"}})
	const want = "ok     Node         26.4.0\nok     Docker       29.6.1\n\nTodo listo.\n"
	if out.String() != want {
		t.Errorf("informe:\n%s\nse esperaba:\n%s", out.String(), want)
	}
}

// Si alguien cambia la forma de las versiones en el repo, doctor deja de poder leerlas.
func TestDiagnoseLeeLasVersionesDelRepo(t *testing.T) {
	none := func(string, string, ...string) (string, error) { return "", exec.ErrNotFound }
	if _, err := diagnose("../../..", none); err != nil {
		t.Error(err)
	}
}

func TestDoctorSinVersionFijada(t *testing.T) {
	root := repo(t)
	if err := os.WriteFile(filepath.Join(root, "web/package.json"), []byte(`{"engines": {}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if exit := doctor(&out, root, run); exit != 2 || !strings.Contains(out.String(), "package.json") {
		t.Errorf("salida = %d con %q, se esperaba 2 y el nombre de package.json", exit, out.String())
	}
}

func TestRun(t *testing.T) {
	// Fuera de un módulo, go responde el dispositivo nulo: si run ignorara dir, daría el go.mod de backend.
	out, err := run(t.TempDir(), "go", "env", "GOMOD")
	if err != nil || out != os.DevNull {
		t.Errorf("run = %q, %v; se esperaba %q", out, err, os.DevNull)
	}
	if _, err := run(".", "programa-que-no-existe"); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("error = %v, se esperaba exec.ErrNotFound", err)
	}
}

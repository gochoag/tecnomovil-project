// Command doctor revisa que el equipo tenga lo que pide el proyecto (task doctor). Solo diagnostica: no instala nada.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// result es una revisión: sin fix está bien, y si es optional solo avisa.
type result struct {
	name, detail, fix string
	optional          bool
}

// runner ejecuta un comando en dir y devuelve su salida; las pruebas lo reemplazan.
type runner func(dir, name string, args ...string) (string, error)

func main() {
	os.Exit(doctor(os.Stdout, os.Args[1], run))
}

// doctor imprime el informe y devuelve el código de salida: 1 si falta algo, 2 si no pudo revisar.
func doctor(w io.Writer, root string, run runner) int {
	results, err := diagnose(root, run)
	if err != nil {
		fmt.Fprintln(w, "doctor:", err)
		return 2
	}
	return report(w, results)
}

func run(dir, name string, args ...string) (string, error) {
	// Un Docker remoto que no contesta puede colgarse sin límite.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	// Un hijo que heredó la salida (docker compose, un .bat) la mantendría abierta.
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func diagnose(root string, run runner) ([]result, error) {
	packageJSON := filepath.Join(root, "web", "package.json")
	node, errNode := pinned(packageJSON, `"node": "\^([\d.]+)"`)
	pnpm, errPnpm := pinned(packageJSON, `"packageManager": "pnpm@([\d.]+)`)
	flutter, errFlutter := pinned(filepath.Join(root, "pos", "pubspec.yaml"), `flutter: ">=([\d.]+)"`)
	if err := errors.Join(errNode, errPnpm, errFlutter); err != nil {
		return nil, err
	}

	return []result{
		// Go descarga solo la versión de go.mod, y la de Task la exige el Taskfile.
		{name: "Go", detail: runtime.Version()},
		tool(run, root, "Node", "la "+major(node), func(v string) bool {
			return major(v) == major(node) && atLeast(v, node)
		}, "node", "--version"),
		// Fuera de web/: dentro, pnpm descarga la versión de packageManager antes de responder.
		tool(run, root, "pnpm", "la "+major(pnpm), func(v string) bool {
			return major(v) == major(pnpm)
		}, "pnpm", "--version"),
		tool(run, root, "Flutter", "la "+flutter+" o posterior", func(v string) bool {
			return atLeast(v, flutter)
		}, "flutter", "--version"),
		docker(run, root),
		setup(run, root),
		python(run, root),
	}, nil
}

// pinned lee del repo la versión que fija para una herramienta.
func pinned(path, pattern string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	match := regexp.MustCompile(pattern).FindSubmatch(data)
	if match == nil {
		return "", fmt.Errorf("%s no tiene una versión con la forma %s", path, pattern)
	}
	return string(match[1]), nil
}

var versionRe = regexp.MustCompile(`\d+\.\d+\.\d+`)

func tool(run runner, dir, name, want string, valid func(string) bool, cmd string, args ...string) result {
	out, err := run(dir, cmd, args...)
	r := result{name: name, detail: versionRe.FindString(out)}
	switch {
	case errors.Is(err, exec.ErrNotFound):
		r.detail = "no está instalado"
	case err != nil:
		r.detail = "no responde: " + err.Error()
	case valid(r.detail):
		return r
	}
	r.fix = "instala " + want + " (docs/inicio.md, sección 1)"
	return r
}

func docker(run runner, root string) result {
	version, err := run(root, "docker", "version", "--format", "{{.Server.Version}}")
	if errors.Is(err, exec.ErrNotFound) {
		return result{name: "Docker", detail: "no está instalado", fix: "instálalo (docs/inicio.md, sección 1)"}
	}
	if err != nil {
		return result{name: "Docker", detail: "no responde", fix: "enciéndelo y repite task doctor"}
	}
	if _, err := run(root, "docker", "compose", "version"); err != nil {
		return result{name: "Docker", detail: "falta Docker Compose v2", fix: "instala el plugin compose (docs/inicio.md, sección 1)"}
	}
	return result{name: "Docker", detail: version}
}

// setup mira lo que deja task setup. De los .env solo comprueba que existan: nunca los lee.
func setup(run runner, root string) result {
	var missing []string
	for _, path := range []string{
		"backend/.env", "deploy/deploy-dev/.env", "backend/.bin/lefthook*",
		"web/node_modules", "pos/.dart_tool/package_config.json",
	} {
		if found, _ := filepath.Glob(filepath.Join(root, path)); found == nil {
			missing = append(missing, strings.TrimSuffix(path, "*"))
		}
	}
	// git da la ruta del hook aunque haya core.hooksPath o worktrees.
	hook, _ := run(root, "git", "rev-parse", "--git-path", "hooks/pre-push")
	if !filepath.IsAbs(hook) {
		hook = filepath.Join(root, hook)
	}
	if data, err := os.ReadFile(hook); err != nil || !strings.Contains(string(data), "lefthook") {
		missing = append(missing, "los hooks de git")
	}
	if missing != nil {
		return result{name: "Preparación", detail: "falta " + strings.Join(missing, ", "), fix: "task setup"}
	}
	return result{name: "Preparación", detail: ".env, dependencias y hooks"}
}

// python es opcional. En Windows, python3 suele ser el atajo a la tienda.
func python(run runner, root string) result {
	for _, name := range []string{"python3", "python"} {
		if out, err := run(root, name, "--version"); err == nil && strings.HasPrefix(out, "Python 3.") {
			return result{name: "Python 3", detail: versionRe.FindString(out)}
		}
	}
	return result{
		name: "Python 3", detail: "no está; solo lo usa la skill ui-ux-pro-max",
		fix: "opcional (docs/inicio.md, sección 1)", optional: true,
	}
}

func major(version string) string {
	m, _, _ := strings.Cut(version, ".")
	return m
}

// atLeast compara versiones numéricas; la parte que falta cuenta como 0.
func atLeast(have, want string) bool {
	h, w := strings.Split(have, "."), strings.Split(want, ".")
	for i := range max(len(h), len(w)) {
		if a, b := part(h, i), part(w, i); a != b {
			return a > b
		}
	}
	return true
}

func part(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, _ := strconv.Atoi(parts[i])
	return n
}

// report imprime el resultado y devuelve 1 si falta algo obligatorio.
func report(w io.Writer, results []result) int {
	exit := 0
	for _, r := range results {
		label := "ok"
		switch {
		case r.fix != "" && r.optional:
			label = "aviso"
		case r.fix != "":
			label = "FALTA"
			exit = 1
		}
		fmt.Fprintf(w, "%-6s %-12s %s\n", label, r.name, r.detail)
		if r.fix != "" {
			fmt.Fprintf(w, "       → %s\n", r.fix)
		}
	}
	if exit == 0 {
		fmt.Fprintln(w, "\nTodo listo.")
	} else {
		fmt.Fprintln(w, "\nArregla cada FALTA y repite task doctor.")
	}
	return exit
}

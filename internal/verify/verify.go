// Package verify comprueba que el código que acaba de editar una IA compila y
// pasa los tests. Si falla, Batuta le devuelve el error a la IA para que lo
// arregle sola (con un máximo de intentos, para no gastar cuota sin límite).
//
// Los comandos se ejecutan SIN shell (argumentos directos), con timeout.
package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Check es un comando de verificación.
type Check struct {
	Label string
	Cmd   []string
}

// Parse convierte los comandos de la config ("go test ./...") en Checks.
func Parse(cmds []string) []Check {
	var out []Check
	for _, c := range cmds {
		if f := strings.Fields(c); len(f) > 0 {
			out = append(out, Check{Label: strings.TrimSpace(c), Cmd: f})
		}
	}
	return out
}

// Detect adivina cómo verificar un proyecto mirando sus archivos.
func Detect(dir string) []Check {
	has := func(names ...string) bool {
		for _, n := range names {
			if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
				return true
			}
		}
		return false
	}
	switch {
	case has("go.mod"):
		return Parse([]string{"go build ./...", "go vet ./...", "go test ./..."})
	case has("Cargo.toml"):
		return Parse([]string{"cargo check", "cargo test"})
	case has("package.json"):
		return nodeChecks(dir)
	case has("pyproject.toml", "pytest.ini", "setup.cfg", "tox.ini"):
		return Parse([]string{"python -m pytest -q -x"})
	case has("CMakeLists.txt"):
		return nil // demasiado variable: que lo defina el usuario en `verificar`
	case has("Makefile"):
		return Parse([]string{"make"})
	}
	return nil
}

func nodeChecks(dir string) []Check {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return nil
	}
	var cmds []string
	for _, s := range []string{"typecheck", "lint", "build", "test"} {
		v, ok := pkg.Scripts[s]
		if !ok || strings.Contains(v, "no test specified") {
			continue
		}
		cmds = append(cmds, "npm run "+s)
		if s == "test" {
			cmds[len(cmds)-1] = "npm test"
		}
		if s == "lint" || s == "build" {
			// solo lo rápido y barato por defecto
			cmds = cmds[:len(cmds)-1]
		}
	}
	return Parse(cmds)
}

// Result es el resultado de verificar.
type Result struct {
	OK       bool
	Label    string // el comando que falló (o el último que pasó)
	Output   string // salida (recortada) del que falló
	Duration time.Duration
	Ran      int // comandos ejecutados
}

// Run ejecuta los checks en orden y se detiene en el primer fallo.
func Run(ctx context.Context, dir string, checks []Check, timeout time.Duration) Result {
	start := time.Now()
	res := Result{OK: true}
	for _, c := range checks {
		cctx, cancel := context.WithTimeout(ctx, timeout)
		cmd := exec.CommandContext(cctx, c.Cmd[0], c.Cmd[1:]...)
		cmd.Dir = dir
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		err := cmd.Run()
		timedOut := cctx.Err() == context.DeadlineExceeded
		cancel()
		res.Ran++
		res.Label = c.Label
		if err != nil {
			res.OK = false
			res.Output = Tail(buf.String(), 6000)
			if timedOut {
				res.Output = fmt.Sprintf("(se agotó el tiempo: %s)\n%s", timeout, res.Output)
			} else if ctx.Err() != nil {
				res.Output = "(cancelado)"
			}
			break
		}
	}
	res.Duration = time.Since(start)
	return res
}

// Tail se queda con el final de la salida (donde suele estar el error).
func Tail(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	s = s[len(s)-max:]
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return "…\n" + s
}

// FixPrompt es lo que se le dice a la IA cuando la verificación falla.
func FixPrompt(r Result, attempt, max int) string {
	return fmt.Sprintf("Acabo de ejecutar `%s` tras tus cambios y FALLA (intento de arreglo %d de %d). "+
		"Arregla el problema editando los archivos; no cambies lo que ya funciona ni borres tests para que pasen. "+
		"Salida:\n\n%s", r.Label, attempt, max, r.Output)
}

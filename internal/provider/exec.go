package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// maxOutput limita lo que leemos de una CLI para no agotar memoria
// si algo se descontrola (32 MiB es de sobra para respuestas JSON).
const maxOutput = 32 << 20

// Exec ejecuta un binario SIN shell (nada de "sh -c"): los argumentos
// se pasan tal cual, así un prompt nunca puede inyectar comandos.
func Exec(ctx context.Context, dir string, stdin string, name string, args ...string) (stdout []byte, err error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = SafeEnv() // REGLA Nº 1: nunca pasar claves de API de pago a las CLIs
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb limitedBuffer
	out.limit, errb.limit = maxOutput, 1<<20
	cmd.Stdout, cmd.Stderr = &out, &errb

	runErr := cmd.Run()
	if ctx.Err() != nil {
		return out.Bytes(), fmt.Errorf("%s: %w", name, ctx.Err())
	}
	if runErr != nil {
		var execErr *exec.Error
		if errors.As(runErr, &execErr) {
			return nil, fmt.Errorf("%s: %w", name, ErrNotInstalled)
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if IsAuthMessage(msg) {
			return out.Bytes(), fmt.Errorf("%s: %w (abre `%s` en una terminal e inicia sesión)", name, ErrAuth, name)
		}
		return out.Bytes(), fmt.Errorf("%s falló: %v: %s", name, runErr, truncate(msg, 500))
	}
	return out.Bytes(), nil
}

// LookPath comprueba que un binario existe.
func LookPath(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	return nil
}

type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// IsAuthMessage detecta mensajes de "inicia sesión" de las CLIs.
func IsAuthMessage(s string) bool {
	s = strings.ToLower(s)
	for _, k := range []string{"authentication required", "please log in", "please login", "not logged in", "run /login", "oauth2/auth"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

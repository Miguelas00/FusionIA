package provider

import (
	"bufio"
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
	return out.Bytes(), runError(ctx, name, runErr, errb.String(), out.String())
}

// ExecLines es como Exec pero entrega la salida línea a línea mientras la
// CLI trabaja (para respuestas en vivo con --output-format stream-json).
func ExecLines(ctx context.Context, dir string, stdin string, onLine func([]byte), name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = SafeEnv() // REGLA Nº 1: nunca pasar claves de API de pago a las CLIs
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var errb limitedBuffer
	errb.limit = 1 << 20
	cmd.Stderr = &errb
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return runError(ctx, name, err, "", "")
	}
	sc := bufio.NewScanner(pipe)
	sc.Buffer(make([]byte, 64*1024), maxOutput)
	var last []byte // por si falla: la última línea suele explicar el motivo
	for sc.Scan() {
		line := sc.Bytes()
		last = append(last[:0], line...)
		onLine(line)
	}
	if err := sc.Err(); err != nil {
		_ = cmd.Process.Kill()
	}
	runErr := cmd.Wait()
	return runError(ctx, name, runErr, errb.String(), string(last))
}

// runError traduce el resultado de un proceso a los errores de Batuta.
func runError(ctx context.Context, name string, runErr error, stderr, stdout string) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", name, ctx.Err())
	}
	if runErr == nil {
		return nil
	}
	var execErr *exec.Error
	if errors.As(runErr, &execErr) {
		return fmt.Errorf("%s: %w", name, ErrNotInstalled)
	}
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		msg = strings.TrimSpace(stdout)
	}
	if IsAuthMessage(msg) {
		return fmt.Errorf("%s: %w (abre `%s` en una terminal e inicia sesión)", name, ErrAuth, name)
	}
	return fmt.Errorf("%s falló: %v: %s", name, runErr, truncate(msg, 500))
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

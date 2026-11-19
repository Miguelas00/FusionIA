// Package gitsafe es la red de seguridad de las ediciones: antes de dejar que
// una IA toque tu código se guarda una "foto" del proyecto (un árbol de git,
// incluyendo archivos nuevos sin añadir), y después se puede ver qué cambió
// (/diff) y volver atrás (/deshacer).
//
// No toca tu índice, ni tus ramas, ni tu historial: la foto usa un índice
// temporal y solo deja objetos sueltos en .git (que git limpia solo).
package gitsafe

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrNotRepo: la carpeta no está dentro de un repositorio git.
var ErrNotRepo = errors.New("la carpeta no es un repositorio git")

// Change es un archivo que cambió entre la foto y ahora.
type Change struct {
	Status  byte // 'A' nuevo, 'M' modificado, 'D' borrado
	Path    string
	Added   int
	Deleted int
}

// Snapshot es la foto del proyecto antes de una edición.
type Snapshot struct {
	Root string // raíz del repositorio
	Tree string // hash del árbol
}

func git(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Root devuelve la raíz del repositorio que contiene dir.
func Root(dir string) (string, error) {
	out, err := git(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", ErrNotRepo
	}
	return strings.TrimSpace(out), nil
}

// IsRepo dice si dir está dentro de un repositorio git.
func IsRepo(dir string) bool {
	_, err := Root(dir)
	return err == nil
}

// Take saca una foto del proyecto tal como está ahora (respeta .gitignore).
func Take(dir string) (Snapshot, error) {
	root, err := Root(dir)
	if err != nil {
		return Snapshot{}, err
	}
	tmp, err := os.MkdirTemp("", "batuta-idx-")
	if err != nil {
		return Snapshot{}, err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	_, _ = git(root, env, "read-tree", "HEAD") // sin commits todavía: se ignora el error
	if _, err := git(root, env, "add", "-A"); err != nil {
		return Snapshot{}, err
	}
	tree, err := git(root, env, "write-tree")
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Root: root, Tree: strings.TrimSpace(tree)}, nil
}

// Changes lista lo que cambió desde la foto.
func (s Snapshot) Changes() ([]Change, error) {
	now, err := Take(s.Root)
	if err != nil {
		return nil, err
	}
	if now.Tree == s.Tree {
		return nil, nil
	}
	names, err := git(s.Root, nil, "diff", "--no-renames", "--name-status", s.Tree, now.Tree)
	if err != nil {
		return nil, err
	}
	var out []Change
	idx := map[string]int{}
	for _, l := range strings.Split(strings.TrimSpace(names), "\n") {
		st, p, ok := strings.Cut(l, "\t")
		if !ok || st == "" {
			continue
		}
		idx[p] = len(out)
		out = append(out, Change{Status: st[0], Path: p})
	}
	nums, err := git(s.Root, nil, "diff", "--no-renames", "--numstat", s.Tree, now.Tree)
	if err == nil {
		for _, l := range strings.Split(strings.TrimSpace(nums), "\n") {
			f := strings.SplitN(l, "\t", 3)
			if len(f) != 3 {
				continue
			}
			if i, ok := idx[f[2]]; ok {
				out[i].Added, _ = strconv.Atoi(f[0]) // "-" en binarios → 0
				out[i].Deleted, _ = strconv.Atoi(f[1])
			}
		}
	}
	return out, nil
}

// Diff devuelve el diff completo (unificado) desde la foto hasta ahora.
func (s Snapshot) Diff() (string, error) {
	now, err := Take(s.Root)
	if err != nil {
		return "", err
	}
	return git(s.Root, nil, "diff", "--no-renames", "--color=never", s.Tree, now.Tree)
}

// Restore devuelve el proyecto al estado de la foto: borra lo nuevo y
// recupera lo modificado o borrado. Devuelve las rutas tocadas.
func (s Snapshot) Restore() ([]string, error) {
	changes, err := s.Changes()
	if err != nil {
		return nil, err
	}
	var touched []string
	for _, c := range changes {
		full := filepath.Join(s.Root, c.Path)
		switch c.Status {
		case 'A':
			if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
				return touched, err
			}
			removeEmptyParents(s.Root, filepath.Dir(full))
		default:
			if _, err := git(s.Root, nil, "restore", "--source="+s.Tree, "--worktree", "--", c.Path); err != nil {
				return touched, err
			}
		}
		touched = append(touched, c.Path)
	}
	return touched, nil
}

// removeEmptyParents borra carpetas que se quedaron vacías (sin salir de root).
func removeEmptyParents(root, dir string) {
	for dir != root && strings.HasPrefix(dir, root) {
		if err := os.Remove(dir); err != nil { // falla si no está vacía
			return
		}
		dir = filepath.Dir(dir)
	}
}

// Totals suma líneas añadidas y borradas.
func Totals(cs []Change) (added, deleted int) {
	for _, c := range cs {
		added += c.Added
		deleted += c.Deleted
	}
	return
}

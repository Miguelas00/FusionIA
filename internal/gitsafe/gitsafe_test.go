package gitsafe

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func repo(t *testing.T) string {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "a.txt"), "uno\ndos\n")
	write(t, filepath.Join(dir, "b.txt"), "borrame\n")
	write(t, filepath.Join(dir, ".gitignore"), "ignorado.log\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "inicial")
	return dir
}

func TestNotRepo(t *testing.T) {
	if IsRepo(t.TempDir()) {
		t.Fatal("una carpeta vacía no es un repo")
	}
	if _, err := Take(t.TempDir()); err != ErrNotRepo {
		t.Fatalf("err = %v", err)
	}
}

func TestSnapshotChangesRestore(t *testing.T) {
	dir := repo(t)
	// trabajo previo sin commitear: debe conservarse al deshacer
	write(t, filepath.Join(dir, "previo.txt"), "mío\n")
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cs, _ := snap.Changes(); len(cs) != 0 {
		t.Fatalf("sin cambios, got %v", cs)
	}

	// la "IA" edita: modifica, borra, crea (y algo ignorado)
	write(t, filepath.Join(dir, "a.txt"), "uno\nDOS\ntres\n")
	os.Remove(filepath.Join(dir, "b.txt"))
	write(t, filepath.Join(dir, "sub", "nuevo.go"), "package x\n")
	write(t, filepath.Join(dir, "ignorado.log"), "no cuenta\n")

	cs, err := snap.Changes()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]byte{}
	for _, c := range cs {
		got[c.Path] = c.Status
	}
	want := map[string]byte{"a.txt": 'M', "b.txt": 'D', "sub/nuevo.go": 'A'}
	if len(got) != len(want) {
		t.Fatalf("cambios = %v", cs)
	}
	for p, s := range want {
		if got[p] != s {
			t.Errorf("%s: %c, quería %c", p, got[p], s)
		}
	}
	if a, d := Totals(cs); a < 3 || d < 1 {
		t.Errorf("totales raros: +%d -%d", a, d)
	}
	if d, _ := snap.Diff(); d == "" {
		t.Error("diff vacío")
	}

	if _, err := snap.Restore(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "uno\ndos\n" {
		t.Errorf("a.txt no restaurado: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err != nil {
		t.Error("b.txt no recuperado")
	}
	if _, err := os.Stat(filepath.Join(dir, "sub")); !os.IsNotExist(err) {
		t.Error("la carpeta nueva debía desaparecer")
	}
	if _, err := os.Stat(filepath.Join(dir, "previo.txt")); err != nil {
		t.Error("el trabajo previo se perdió")
	}
	if cs, _ := snap.Changes(); len(cs) != 0 {
		t.Errorf("tras deshacer quedan cambios: %v", cs)
	}
}

func TestRepoWithoutCommits(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "x.txt"), "x\n")
	snap, err := Take(dir)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "y.txt"), "y\n")
	cs, _ := snap.Changes()
	if len(cs) != 1 || cs[0].Status != 'A' {
		t.Fatalf("cambios = %v", cs)
	}
}

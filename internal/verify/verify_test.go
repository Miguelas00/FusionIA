package verify

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDetect(t *testing.T) {
	d := t.TempDir()
	if Detect(d) != nil {
		t.Fatal("carpeta vacía: nada que verificar")
	}
	os.WriteFile(filepath.Join(d, "go.mod"), []byte("module x\n"), 0o644)
	cs := Detect(d)
	if len(cs) != 3 || cs[2].Label != "go test ./..." {
		t.Fatalf("go: %+v", cs)
	}
	n := t.TempDir()
	os.WriteFile(filepath.Join(n, "package.json"), []byte(`{"scripts":{"test":"vitest","build":"vite build","typecheck":"tsc"}}`), 0o644)
	cs = Detect(n)
	if len(cs) != 2 || cs[0].Label != "npm run typecheck" || cs[1].Label != "npm test" {
		t.Fatalf("node: %+v", cs)
	}
	m := t.TempDir()
	os.WriteFile(filepath.Join(m, "package.json"), []byte(`{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`), 0o644)
	if Detect(m) != nil {
		t.Fatal("el test por defecto de npm no cuenta")
	}
}

func TestRun(t *testing.T) {
	d := t.TempDir()
	ok := Run(context.Background(), d, Parse([]string{"true", "echo hola"}), time.Second)
	if !ok.OK || ok.Ran != 2 {
		t.Fatalf("%+v", ok)
	}
	bad := Run(context.Background(), d, Parse([]string{"true", "ls /no/existe/xyz", "echo nunca"}), time.Second)
	if bad.OK || bad.Ran != 2 || bad.Label != "ls /no/existe/xyz" || bad.Output == "" {
		t.Fatalf("debe parar en el primer fallo: %+v", bad)
	}
	slow := Run(context.Background(), d, Parse([]string{"sleep 5"}), 100*time.Millisecond)
	if slow.OK || !strings.Contains(slow.Output, "tiempo") {
		t.Fatalf("timeout: %+v", slow)
	}
	missing := Run(context.Background(), d, Parse([]string{"comando-que-no-existe-xyz"}), time.Second)
	if missing.OK {
		t.Fatal("un comando inexistente es un fallo")
	}
}

func TestTail(t *testing.T) {
	long := strings.Repeat("linea\n", 5000)
	if got := Tail(long, 100); len(got) > 120 || !strings.HasPrefix(got, "…") {
		t.Fatalf("%d %q", len(got), got[:10])
	}
	if Tail("corto", 100) != "corto" {
		t.Fatal()
	}
}

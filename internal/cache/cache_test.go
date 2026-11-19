package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
)

func TestCacheRoundTripAndKey(t *testing.T) {
	c, _ := Open(t.TempDir(), time.Hour)
	tg := config.Target{Provider: "agy", Model: "x"}
	f := filepath.Join(t.TempDir(), "enunciado.md")
	os.WriteFile(f, []byte("versión 1"), 0o644)
	req := provider.Request{Prompt: "resume", Files: []string{f}, Cacheable: true}
	k1 := Key(tg, req)
	c.Put(k1, &provider.Response{Text: "resumen"})
	if r, ok := c.Get(k1); !ok || r.Text != "resumen" {
		t.Fatal("debería recuperarse")
	}
	os.WriteFile(f, []byte("versión 2"), 0o644)
	if Key(tg, req) == k1 {
		t.Fatal("si cambia el contenido del adjunto, la clave debe cambiar")
	}
	if Key(config.Target{Provider: "claude", Model: "opus"}, req) == k1 {
		t.Fatal("otra IA, otra clave")
	}
	// caducidad
	c.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, ok := c.Get(k1); ok {
		t.Fatal("caducada no debe devolverse")
	}
}

func TestCacheableRules(t *testing.T) {
	if !Cacheable(provider.Request{Cacheable: true}) {
		t.Error("un paso normal se puede cachear")
	}
	for _, r := range []provider.Request{
		{Cacheable: false},
		{Cacheable: true, SessionID: "s"},
		{Cacheable: true, AllowEdits: true},
	} {
		if Cacheable(r) {
			t.Errorf("no se debe cachear: %+v", r)
		}
	}
	if c, _ := Open(t.TempDir(), 0); c != nil {
		t.Error("ttl 0 = sin caché")
	}
}

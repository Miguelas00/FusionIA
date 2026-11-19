package usage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
)

func TestQuotaKey(t *testing.T) {
	cases := map[config.Target]string{
		{Provider: "claude", Model: "opus"}:              "claude", // cuota de cuenta
		{Provider: "agy", Model: "gemini-3.8-flash-low"}: "agy:gemini-3.8-flash-low",
		{Provider: "agy"}:                                "agy",
	}
	for in, want := range cases {
		if got := QuotaKey(in); got != want {
			t.Errorf("QuotaKey(%v) = %q; quiero %q", in, got, want)
		}
	}
}

func TestQuotaCooldown(t *testing.T) {
	s, _ := Open(t.TempDir())
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	opus := config.Target{Provider: "claude", Model: "opus"}
	haiku := config.Target{Provider: "claude", Model: "haiku"}
	if err := s.MarkExhausted(opus, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ExhaustedUntil(haiku); !ok {
		t.Error("en claude la cuota es de cuenta: haiku también debería estar agotado")
	}
	now = now.Add(61 * time.Minute)
	if _, ok := s.ExhaustedUntil(opus); ok {
		t.Error("tras el cooldown debería volver a estar disponible")
	}
}

func TestResetAndRecord(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	a := config.Target{Provider: "agy", Model: "x"}
	s.MarkExhausted(a, time.Hour)
	if st, _ := s.Exhausted(); len(st) != 1 {
		t.Fatalf("esperaba 1 agotado: %v", st)
	}
	s.ResetQuota("")
	if st, _ := s.Exhausted(); len(st) != 0 {
		t.Fatalf("esperaba 0 tras reset: %v", st)
	}
	s.Record(Entry{Target: "agy:x", OK: true, Tokens: 10})
	s.Record(Entry{Target: "claude", OK: false, Error: "boom"})
	b, _ := os.ReadFile(filepath.Join(dir, "usage.jsonl"))
	if strings.Count(string(b), "\n") != 2 {
		t.Fatalf("esperaba 2 líneas:\n%s", b)
	}
}

func TestLimitsStopBeforeRunningOut(t *testing.T) {
	s, _ := Open(t.TempDir())
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	opus := config.Target{Provider: "claude", Model: "opus"}
	reset := now.Add(3 * time.Hour)
	s.SaveLimits("claude", provider.Limits{Windows: []provider.Window{
		{Name: "five_hour", Utilization: 0.50, ResetsAt: reset},
		{Name: "seven_day", Utilization: 0.30, ResetsAt: now.Add(72 * time.Hour)},
	}})
	if _, ok := s.ExhaustedUntil(opus); ok {
		t.Fatal("al 50 % todavía se puede usar")
	}
	s.SaveLimits("claude", provider.Limits{Windows: []provider.Window{{Name: "five_hour", Utilization: 0.97, ResetsAt: reset}}})
	until, ok := s.ExhaustedUntil(opus)
	if !ok || !until.Equal(reset) {
		t.Fatalf("al 97 %% debería parar hasta el reinicio: %v %v", until, ok)
	}
	now = reset.Add(time.Minute)
	if _, ok := s.ExhaustedUntil(opus); ok {
		t.Fatal("tras el reinicio vuelve a estar disponible")
	}
	if l, ok := s.Limits("claude"); !ok || l.Windows[0].Utilization != 0.97 {
		t.Fatal("no se guardaron los límites")
	}
}

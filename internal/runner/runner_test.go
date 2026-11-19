package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

type fake struct {
	name  string
	err   error
	calls int
}

func (f *fake) Name() string                                     { return f.name }
func (f *fake) Available(context.Context) error                  { return nil }
func (f *fake) Models(context.Context) ([]provider.Model, error) { return nil, nil }
func (f *fake) Run(_ context.Context, req provider.Request) (*provider.Response, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &provider.Response{Provider: f.name, Model: req.Model, Text: "ok de " + f.name}, nil
}

func tg(s string) config.Target { t, _ := config.ParseTarget(s); return t }

func TestFallbackOnQuota(t *testing.T) {
	claude := &fake{name: "claude", err: provider.ErrQuota}
	agy := &fake{name: "agy"}
	store, _ := usage.Open(t.TempDir())
	var fellBack []string
	r := &Runner{
		Providers:  map[string]provider.Provider{"claude": claude, "agy": agy},
		Store:      store,
		Cooldown:   time.Hour,
		OnFallback: func(from config.Target, _ error) { fellBack = append(fellBack, from.String()) },
	}
	d := router.Decision{Chain: []config.Target{tg("claude:sonnet"), tg("agy:claude-sonnet-4-6")}}
	res, err := r.Run(context.Background(), d, provider.Request{Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Target.String() != "agy:claude-sonnet-4-6" || res.Attempts != 2 || res.Model != "claude-sonnet-4-6" {
		t.Fatalf("resultado inesperado: %+v", res)
	}
	if len(fellBack) != 1 || fellBack[0] != "claude:sonnet" {
		t.Fatalf("OnFallback: %v", fellBack)
	}
	if _, ok := store.ExhaustedUntil(tg("claude:haiku")); !ok {
		t.Fatal("claude debería quedar marcado sin cuota")
	}
}

func TestNormalErrorStops(t *testing.T) {
	claude := &fake{name: "claude", err: errors.New("prompt inválido")}
	agy := &fake{name: "agy"}
	r := &Runner{Providers: map[string]provider.Provider{"claude": claude, "agy": agy}}
	d := router.Decision{Chain: []config.Target{tg("claude"), tg("agy")}}
	if _, err := r.Run(context.Background(), d, provider.Request{}); err == nil {
		t.Fatal("esperaba error")
	}
	if agy.calls != 0 {
		t.Fatal("no debería gastar cuota de agy por un error que no es de cuota")
	}
}

func TestForcedNoFallback(t *testing.T) {
	claude := &fake{name: "claude", err: provider.ErrQuota}
	agy := &fake{name: "agy"}
	r := &Runner{Providers: map[string]provider.Provider{"claude": claude, "agy": agy}}
	d := router.Decision{Forced: true, Chain: []config.Target{tg("claude")}}
	if _, err := r.Run(context.Background(), d, provider.Request{}); !errors.Is(err, provider.ErrQuota) {
		t.Fatalf("esperaba ErrQuota, obtuve %v", err)
	}
}

func TestFallbackOnAuth(t *testing.T) {
	agy := &fake{name: "agy", err: provider.ErrAuth}
	claude := &fake{name: "claude"}
	r := &Runner{Providers: map[string]provider.Provider{"claude": claude, "agy": agy}}
	d := router.Decision{Chain: []config.Target{tg("agy:x"), tg("claude:haiku")}}
	res, err := r.Run(context.Background(), d, provider.Request{})
	if err != nil || res.Target.String() != "claude:haiku" {
		t.Fatalf("debería pasar a claude si agy no tiene sesión: %+v %v", res, err)
	}
}

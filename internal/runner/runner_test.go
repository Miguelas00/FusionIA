package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Miguelas00/FusionIA/internal/cache"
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

type streamer struct{ fake }

func (s *streamer) RunStream(_ context.Context, req provider.Request, on func(provider.Event)) (*provider.Response, error) {
	on(provider.Event{Text: "ho"})
	on(provider.Event{Text: "la"})
	return &provider.Response{Provider: s.name, Text: "hola"}, nil
}

func TestStreamingUsedWhenAvailable(t *testing.T) {
	s := &streamer{fake{name: "agy"}}
	var got string
	r := &Runner{Providers: map[string]provider.Provider{"agy": s}, OnEvent: func(_ config.Target, e provider.Event) { got += e.Text }}
	res, err := r.Run(context.Background(), router.Decision{Chain: []config.Target{tg("agy")}}, provider.Request{})
	if err != nil || res.Text != "hola" || got != "hola" || s.calls != 0 {
		t.Fatalf("debería usar RunStream y pasar los trozos: %q %+v %v", got, res, err)
	}
}

type overageAI struct{ fake }

func (o *overageAI) Run(context.Context, provider.Request) (*provider.Response, error) {
	return &provider.Response{Provider: "claude", Text: "x", Limits: &provider.Limits{UsingOverage: true}}, nil
}

func TestOverageBlocksProvider(t *testing.T) {
	store, _ := usage.Open(t.TempDir())
	r := &Runner{Providers: map[string]provider.Provider{"claude": &overageAI{fake{name: "claude"}}}, Store: store}
	_, err := r.Run(context.Background(), router.Decision{Chain: []config.Target{tg("claude:opus")}}, provider.Request{})
	if !errors.Is(err, provider.ErrPaidAPI) {
		t.Fatalf("uso extra de pago debería bloquear: %v", err)
	}
	if _, ok := store.ExhaustedUntil(tg("claude:haiku")); !ok {
		t.Fatal("claude debería quedar bloqueado")
	}
}

func TestCacheAvoidsSecondCall(t *testing.T) {
	agy := &fake{name: "agy"}
	c, _ := cache.Open(t.TempDir(), time.Hour)
	r := &Runner{Providers: map[string]provider.Provider{"agy": agy}, Cache: c}
	d := router.Decision{Chain: []config.Target{tg("agy:x")}}
	req := provider.Request{Prompt: "paso 1", Cacheable: true}
	r.Run(context.Background(), d, req)
	res, err := r.Run(context.Background(), d, req)
	if err != nil || !res.Cached || agy.calls != 1 || res.Usage.Total() != 0 {
		t.Fatalf("la segunda vez debería salir de la caché sin llamar: calls=%d %+v", agy.calls, res)
	}
	req.Cacheable = false
	r.Run(context.Background(), d, req)
	if agy.calls != 2 {
		t.Fatal("sin Cacheable debe llamar siempre")
	}
}

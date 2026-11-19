// Package runner ejecuta una decisión del router: prueba los destinos de la
// cadena en orden, salta al siguiente si uno se queda sin cuota y registra
// el uso de cada intento.
package runner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Miguelas00/FusionIA/internal/cache"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

// Runner ejecuta tareas con fallback.
type Runner struct {
	Providers map[string]provider.Provider
	Store     *usage.Store // puede ser nil (no registra)
	Cooldown  time.Duration
	// OnFallback se llama cuando un destino falla (cuota, sesión, no instalada)
	// y se pasa al siguiente.
	OnFallback func(from config.Target, err error)
	// Before permite ajustar la petición para cada destino antes de lanzarla
	// (p.ej. reanudar la sesión de esa IA y darle el contexto que no ha visto).
	Before func(t config.Target, req *provider.Request)
	// OnEvent recibe la respuesta en vivo (si el proveedor lo soporta).
	OnEvent func(t config.Target, e provider.Event)
	// Cache: si no es nil, reutiliza respuestas idénticas de peticiones Cacheable.
	Cache *cache.Cache
}

// Result es la respuesta y el destino que la dio.
type Result struct {
	*provider.Response
	Target   config.Target
	Attempts int
	Cached   bool // reutilizada de la caché: no gastó nada
}

// Run ejecuta la tarea siguiendo la cadena de la decisión.
func (r *Runner) Run(ctx context.Context, d router.Decision, req provider.Request) (*Result, error) {
	var lastErr error
	for i, t := range d.Chain {
		p, ok := r.Providers[t.Provider]
		if !ok {
			lastErr = fmt.Errorf("%s: %w", t.Provider, provider.ErrNotInstalled)
			continue
		}
		attempt := req // copia: lo que se ajuste para un destino no afecta al siguiente
		attempt.Model = t.Model
		if r.Before != nil {
			r.Before(t, &attempt)
		}
		var key string
		if r.Cache != nil && cache.Cacheable(attempt) {
			key = cache.Key(t, attempt)
			if hit, ok := r.Cache.Get(key); ok {
				cached := *hit
				cached.Usage, cached.Duration, cached.Limits = provider.Usage{}, 0, nil
				if r.Store != nil {
					_ = r.Store.Record(usage.Entry{Target: t.String(), Kind: string(d.Kind), Rule: d.Rule, OK: true, Cached: true})
				}
				return &Result{Response: &cached, Target: t, Attempts: i + 1, Cached: true}, nil
			}
		}
		var resp *provider.Response
		var err error
		if sp, ok := p.(provider.Streamer); ok && r.OnEvent != nil {
			resp, err = sp.RunStream(ctx, attempt, func(e provider.Event) { r.OnEvent(t, e) })
		} else {
			resp, err = p.Run(ctx, attempt)
		}
		r.record(t, d, attempt, resp, err)
		if err == nil && resp.Limits != nil && r.Store != nil {
			_ = r.Store.SaveLimits(t.Provider, *resp.Limits)
			if resp.Limits.UsingOverage {
				// ⛔ Regla nº 1: la suscripción ha empezado a cobrar uso extra.
				// Se bloquea este proveedor una semana (batuta quota reset para quitarlo).
				_ = r.Store.MarkExhausted(t, 7*24*time.Hour)
				return nil, fmt.Errorf("%s: %w: la cuenta está usando «uso extra» de pago; Batuta deja de usar %s (desactívalo en la web de la suscripción)",
					t, provider.ErrPaidAPI, t.Provider)
			}
		}
		if err == nil {
			if key != "" {
				r.Cache.Put(key, resp)
			}
			return &Result{Response: resp, Target: t, Attempts: i + 1}, nil
		}
		if ctx.Err() != nil {
			return nil, err
		}
		lastErr = err
		switch {
		case errors.Is(err, provider.ErrQuota):
			if r.Store != nil {
				_ = r.Store.MarkExhausted(t, r.Cooldown)
			}
		case errors.Is(err, provider.ErrNotInstalled), errors.Is(err, provider.ErrAuth), errors.Is(err, provider.ErrPaidAPI):
			// Esta IA no se puede usar ahora mismo: pasar a la siguiente.
		default:
			// Error "normal" (prompt inválido, fallo de la CLI...): no tiene
			// sentido gastar cuota de otra IA repitiendo lo mismo.
			return nil, err
		}
		if d.Forced {
			return nil, err // el usuario eligió este destino: no cambiamos por él
		}
		if i+1 < len(d.Chain) && r.OnFallback != nil {
			r.OnFallback(t, err)
		}
	}
	return nil, fmt.Errorf("ningún destino pudo completar la tarea: %w", lastErr)
}

func (r *Runner) record(t config.Target, d router.Decision, req provider.Request, resp *provider.Response, err error) {
	if r.Store == nil {
		return
	}
	e := usage.Entry{Target: t.String(), Kind: string(d.Kind), Rule: d.Rule, OK: err == nil, Light: req.Light}
	if err != nil {
		e.Error = err.Error()
	}
	if resp != nil {
		e.Model = resp.Model
		e.Tokens = resp.Usage.Total()
		e.DurationMS = resp.Duration.Milliseconds()
	}
	_ = r.Store.Record(e)
}

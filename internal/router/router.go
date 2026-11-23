// Package router decide qué IA (proveedor + modelo) hace cada tarea.
//
// Orden de decisión:
//  1. Si el usuario fuerza un destino (@proveedor[:modelo] o flags) → ese, sin más.
//  2. Si no, se clasifica la tarea y se busca la primera regla que encaja.
//  3. La cadena = destinos de la regla + cadena por defecto (sin duplicados).
//  4. Se quitan los desactivados, no instalados y sin cuota (estos últimos
//     se dejan al final por si acaso no queda nada más).
package router

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
)

// QuotaChecker es lo que el router necesita saber de las cuotas.
type QuotaChecker interface {
	ExhaustedUntil(config.Target) (time.Time, bool)
}

// Router toma decisiones de enrutado.
type Router struct {
	Cfg       *config.Config
	Quota     QuotaChecker    // puede ser nil
	Installed map[string]bool // proveedor conocido → ¿CLI instalada?
}

// Input es lo que se sabe de una tarea antes de ejecutarla.
type Input struct {
	Prompt    string
	FileBytes int64          // tamaño total de archivos adjuntos
	Forced    *config.Target // destino forzado por el usuario
	// Prefer: IA que lleva la conversación. Si el mensaje es un seguimiento
	// sin tipo claro ("hazlo más corto", "¿y lo otro?"), se sigue con ella.
	Prefer *config.Target
}

// Skip es un destino descartado y el motivo.
type Skip struct {
	Target config.Target
	Why    string
}

// Decision es el resultado del router, con todo lo necesario para explicarla.
type Decision struct {
	Kind        Kind
	Level       Level // solo en tareas de programación del chat
	Keywords    []string
	InputTokens int
	Rule        string // nombre de la regla, "por defecto" o "forzado"
	Forced      bool
	Chain       []config.Target // destinos a probar en orden
	Skipped     []Skip
}

// Route decide la cadena de destinos para una tarea.
func (r *Router) Route(in Input) (Decision, error) {
	d := Decision{InputTokens: EstimateTokens(int64(len(in.Prompt)) + in.FileBytes)}
	d.Kind, d.Keywords = Classify(in.Prompt)
	if d.Kind == KindCode {
		d.Level = ClassifyLevel(in.Prompt, d.InputTokens)
	}

	if in.Forced != nil {
		t := *in.Forced
		installed, known := r.Installed[t.Provider]
		switch {
		case !known:
			return d, fmt.Errorf("proveedor desconocido %q", t.Provider)
		case !installed:
			return d, fmt.Errorf("%s no está instalado", t.Provider)
		}
		d.Rule, d.Forced, d.Chain = "forzado", true, []config.Target{t}
		return d, nil
	}

	candidates := r.candidates(&d)
	if in.Prefer != nil && IsFollowUp(d) {
		d.Rule = "seguir conversación"
		candidates = append([]config.Target{*in.Prefer}, slices.DeleteFunc(candidates, func(t config.Target) bool { return t == *in.Prefer })...)
	}
	return d, r.filter(&d, candidates)
}

// ForKind decide para un tipo de tarea ya conocido (pasos de un flujo o
// plan). Si `use` no está vacío, esos destinos van primero.
func (r *Router) ForKind(kind Kind, inputTokens int, use []config.Target) (Decision, error) {
	d := Decision{Kind: kind, InputTokens: inputTokens}
	candidates := r.candidates(&d)
	if len(use) > 0 {
		d.Rule = "elegida por el flujo"
		candidates = append(append([]config.Target{}, use...), slices.DeleteFunc(candidates, func(t config.Target) bool { return slices.Contains(use, t) })...)
	}
	return d, r.filter(&d, candidates)
}

// ForTargets decide usando SOLO estos destinos (p.ej. el planificador).
func (r *Router) ForTargets(kind Kind, rule string, targets []config.Target) (Decision, error) {
	d := Decision{Kind: kind, Rule: rule}
	return d, r.filter(&d, targets)
}

// candidates: destinos de la primera regla que encaja + cadena por defecto.
func (r *Router) candidates(d *Decision) []config.Target {
	var out []config.Target
	d.Rule = "por defecto"
	for _, rule := range r.Cfg.Rules {
		if matches(rule.When, *d) {
			d.Rule = rule.Name
			out = append(out, rule.Use...)
			break
		}
	}
	for _, t := range r.Cfg.Default {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// filter quita desactivados, no instalados y sin cuota (estos al final).
func (r *Router) filter(d *Decision, candidates []config.Target) error {
	var noQuota []config.Target
	for _, t := range candidates {
		switch installed, known := r.Installed[t.Provider]; {
		case slices.Contains(r.Cfg.Disabled, t.Provider) || slices.Contains(r.Cfg.Disabled, t.String()):
			d.Skipped = append(d.Skipped, Skip{t, "desactivado en la config"})
		case !known:
			d.Skipped = append(d.Skipped, Skip{t, "proveedor desconocido"})
		case !installed:
			d.Skipped = append(d.Skipped, Skip{t, "CLI no instalada"})
		default:
			if r.Quota != nil {
				if until, ok := r.Quota.ExhaustedUntil(t); ok {
					d.Skipped = append(d.Skipped, Skip{t, "sin cuota hasta las " + until.Local().Format("15:04")})
					noQuota = append(noQuota, t)
					continue
				}
			}
			d.Chain = append(d.Chain, t)
		}
	}
	// Si todo está sin cuota, se intenta igualmente (puede que ya se haya renovado).
	d.Chain = append(d.Chain, noQuota...)
	if len(d.Chain) == 0 {
		return errors.New("no hay ningún destino disponible (revisa la config y las CLIs instaladas)")
	}
	return nil
}

func matches(m config.Match, d Decision) bool {
	if len(m.Kinds) > 0 && !slices.Contains(m.Kinds, string(d.Kind)) {
		return false
	}
	if len(m.Levels) > 0 && !slices.Contains(m.Levels, string(d.Level)) {
		return false
	}
	return d.InputTokens >= m.MinInputTokens
}

// Explain devuelve la decisión en texto legible.
func (d Decision) Explain() string {
	var b strings.Builder
	if d.Forced {
		fmt.Fprintf(&b, "→ %s (forzado por ti)", d.Chain[0])
		return b.String()
	}
	fmt.Fprintf(&b, "tarea: %s", KindLabel[d.Kind])
	if d.Level != "" {
		fmt.Fprintf(&b, " %s", LevelLabel[d.Level])
	}
	if len(d.Keywords) > 0 {
		fmt.Fprintf(&b, " (por: %s)", strings.Join(d.Keywords, ", "))
	}
	fmt.Fprintf(&b, " · ~%d tokens de entrada · regla: %s\n", d.InputTokens, d.Rule)
	names := make([]string, len(d.Chain))
	for i, t := range d.Chain {
		names[i] = t.String()
	}
	fmt.Fprintf(&b, "→ %s", names[0])
	if len(names) > 1 {
		fmt.Fprintf(&b, "   (si falla por cuota: %s)", strings.Join(names[1:], " → "))
	}
	for _, s := range d.Skipped {
		fmt.Fprintf(&b, "\n  · descartado %s: %s", s.Target, s.Why)
	}
	return b.String()
}

var overrideRe = regexp.MustCompile(`^@([a-z0-9_-]+)(?::([A-Za-z0-9._-]+))?$`)

// ParseOverride detecta "@proveedor" o "@proveedor:modelo" al INICIO del
// prompt. Devuelve el destino (o nil) y el resto del prompt.
func ParseOverride(prompt string) (*config.Target, string) {
	trimmed := strings.TrimSpace(prompt)
	first, rest, _ := strings.Cut(trimmed, " ")
	m := overrideRe.FindStringSubmatch(first)
	if m == nil {
		return nil, prompt
	}
	return &config.Target{Provider: m[1], Model: m[2]}, strings.TrimSpace(rest)
}

// IsFollowUp: el mensaje no tiene un tipo claro (sin palabras clave), así que
// probablemente continúa lo anterior y debe seguir con la misma IA.
func IsFollowUp(d Decision) bool {
	return len(d.Keywords) == 0 && (d.Kind == KindSimple || d.Kind == KindGeneral)
}

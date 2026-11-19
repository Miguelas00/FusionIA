package usage

import (
	"sort"
	"strings"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
)

// Coste fijo aproximado por llamada cuando aún no hay historial (medido).
func defaultCallTokens(t config.Target, light bool) int {
	switch {
	case t.Provider == "claude" && light:
		return 4000
	case t.Provider == "claude" && t.Model == "opus":
		return 60000
	case t.Provider == "claude":
		return 25000
	default: // agy / Gemini
		return 10000
	}
}

// CallTokens estima lo que gasta una llamada a `t`: la mediana de tus últimas
// llamadas reales a esa IA (en el mismo modo), o un valor medido por defecto.
func (s *Store) CallTokens(t config.Target, light bool) int {
	es, err := s.Entries(time.Now().AddDate(0, 0, -30))
	if err != nil {
		return defaultCallTokens(t, light)
	}
	var xs []int
	for i := len(es) - 1; i >= 0 && len(xs) < 30; i-- {
		e := es[i]
		if e.OK && !e.Cached && e.Target == t.String() && e.Light == light && e.Tokens > 0 {
			xs = append(xs, e.Tokens)
		}
	}
	if len(xs) < 3 {
		return defaultCallTokens(t, light)
	}
	sort.Ints(xs)
	return xs[len(xs)/2]
}

// EstimateTask: coste de la llamada + lo que ocupa lo que se le pasa (prompt y
// adjuntos, ~4 bytes por token).
func (s *Store) EstimateTask(t config.Target, light bool, inputTokens int) int {
	return s.CallTokens(t, light) + inputTokens
}

// IsClaude indica si el destino gasta cuota de Claude (la escasa).
func IsClaude(t config.Target) bool { return strings.EqualFold(t.Provider, "claude") }

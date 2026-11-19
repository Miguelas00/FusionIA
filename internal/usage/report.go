package usage

import (
	"fmt"
	"strings"
	"time"
)

// KindLabels: nombres en español de los tipos de tarea (para los informes).
var KindLabels = map[string]string{
	"read": "leer/resumir", "plan": "planificar", "code": "programar", "review": "revisar",
	"simple": "simple", "general": "general", "write": "redactar", "academic": "universidad",
}

// ProviderLabels: nombres para mostrar.
var ProviderLabels = map[string]string{"claude": "Claude", "agy": "Gemini/agy"}

// Report escribe el informe de uso en texto plano (lo usan la CLI y la TUI).
// `style` permite colorear nombres (puede ser nil).
func Report(st Stats, title string, style func(kind, s string) string) string {
	if style == nil {
		style = func(_, s string) string { return s }
	}
	var b strings.Builder
	if st.Total.Calls == 0 && st.Total.Failed == 0 {
		return title + ": sin uso registrado."
	}
	fmt.Fprintf(&b, "%s · %s · %s tokens\n", style("bold", title), calls(st.Total.Calls), Thousands(st.Total.Tokens))

	for _, p := range Keys(st.ByProvider) {
		a := st.ByProvider[p]
		name := ProviderLabels[p]
		if name == "" {
			name = p
		}
		// modelos de este proveedor
		var models []string
		for _, t := range Keys(st.ByTarget) {
			if providerOf(t) == p && st.ByTarget[t].Calls > 0 {
				_, m, _ := strings.Cut(t, ":")
				if m == "" {
					m = "por defecto"
				}
				models = append(models, fmt.Sprintf("%s %d", shortName(m), st.ByTarget[t].Calls))
			}
		}
		line := fmt.Sprintf("  %s %13s · %10s tokens", style(p, padRight(name, 11)), calls(a.Calls), Thousands(a.Tokens))
		if len(models) > 0 {
			line += style("dim", "  ("+strings.Join(models, " · ")+")")
		}
		if a.Light > 0 {
			line += style("dim", fmt.Sprintf(" · ⚡ %d ligeras", a.Light))
		}
		if a.Cached > 0 {
			line += style("dim", fmt.Sprintf(" · ♻ %d de caché", a.Cached))
		}
		if a.Failed > 0 {
			line += style("dim", fmt.Sprintf(" · %d fallidas", a.Failed))
		}
		b.WriteString(line + "\n")
	}

	// Lo importante: cuánto trabajo NO tocó la cuota de Claude.
	if c, g := st.ByProvider["claude"], st.ByProvider["agy"]; g != nil && st.Total.Calls > 0 {
		claudeCalls := 0
		if c != nil {
			claudeCalls = c.Calls
		}
		pct := 100 * g.Calls / max(1, g.Calls+claudeCalls)
		fmt.Fprintf(&b, "  %s\n", style("ok", fmt.Sprintf("→ %d %% de las llamadas las hizo Gemini (cuota de sobra), sin gastar tu Claude", pct)))
	}
	if st.LightSaved > 0 {
		fmt.Fprintf(&b, "  %s\n", style("ok", fmt.Sprintf("→ el modo ligero ahorró ~%s tokens de Claude", Thousands(st.LightSaved))))
	}

	if len(st.ByKind) > 0 {
		var kinds []string
		for _, k := range Keys(st.ByKind) {
			label := KindLabels[k]
			if label == "" {
				label = k
			}
			kinds = append(kinds, fmt.Sprintf("%s %d", label, st.ByKind[k].Calls))
		}
		b.WriteString(style("dim", "  Por tipo: "+strings.Join(kinds, " · ")) + "\n")
	}

	if days := st.Days(); len(days) > 1 {
		b.WriteString(style("dim", "  Por día (tokens):") + "\n")
		maxDay := 1
		for _, d := range days {
			maxDay = max(maxDay, st.ByDay[d]["claude"]+st.ByDay[d]["agy"])
		}
		for _, d := range days {
			t, _ := time.Parse("2006-01-02", d)
			c, g := st.ByDay[d]["claude"], st.ByDay[d]["agy"]
			cw, gw := 30*c/maxDay, 30*g/maxDay
			fmt.Fprintf(&b, "    %s %s%s %s\n", style("dim", dayLabel(t)),
				style("claude", strings.Repeat("▰", cw)), style("agy", strings.Repeat("▰", gw)),
				style("dim", fmt.Sprintf("Claude %s · Gemini %s", Thousands(c), Thousands(g))))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func dayLabel(t time.Time) string {
	dias := []string{"dom", "lun", "mar", "mié", "jue", "vie", "sáb"}
	return fmt.Sprintf("%s %02d", dias[t.Weekday()], t.Day())
}

func shortName(m string) string {
	if i := strings.Index(m, "flash-"); i >= 0 {
		return m[i:]
	}
	return m
}

func padRight(s string, n int) string {
	if r := []rune(s); len(r) < n {
		return s + strings.Repeat(" ", n-len(r))
	}
	return s
}

// Thousands formatea 12345 → "12.345".
func Thousands(n int) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func calls(n int) string {
	if n == 1 {
		return "1 llamada"
	}
	return fmt.Sprintf("%d llamadas", n)
}

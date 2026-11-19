package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/Miguelas00/FusionIA/internal/app"
)

// logo: una batuta dirigiendo dos notas (naranja = Claude, azul = Gemini).
func logo() string {
	b := lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	c := lipgloss.NewStyle().Foreground(colClaude).Bold(true)
	g := lipgloss.NewStyle().Foreground(colAgy).Bold(true)
	lines := []string{
		"   " + c.Render("♪") + "    " + b.Render("╱"),
		"       " + b.Render("╱") + "  " + g.Render("♫"),
		"      " + b.Render("╱"),
		"   " + b.Render("━━●"),
		"  " + b.Render("B A T U T A"),
	}
	return strings.Join(lines, "\n")
}

// welcome es la tarjeta de bienvenida: información a la izquierda y el
// logo arriba a la derecha.
func (m model) welcome() string {
	width := min(max(m.width, 60), 100)

	var left strings.Builder
	left.WriteString(stBold.Render("Bienvenido a ") + stUser.Render("Batuta") + stDim.Render("  v"+app.Version) + "\n")
	left.WriteString(stDim.Render("Dirige tus IAs · solo vuestras suscripciones, nunca APIs de pago") + "\n\n")

	left.WriteString(stDim.Render("IAs") + "\n")
	targets := m.app.Targets()
	for _, name := range app.ProviderOrder {
		if !m.app.Router.Installed[name] {
			left.WriteString("  " + stErr.Render("✗ ") + stDim.Render(pad(name, 7)+"no disponible") + "\n")
			continue
		}
		var models []string
		for _, t := range targets {
			if t.Provider == name {
				models = append(models, shortModel(t.Model))
			}
		}
		sort.SliceStable(models, func(i, j int) bool { return modelRank(models[i]) < modelRank(models[j]) })
		left.WriteString("  " + providerStyle(name).Render("● "+pad(name, 7)) + stDim.Render(strings.Join(models, " · ")) + "\n")
	}
	left.WriteString("\n")

	mode := stOK.Render("automático") + stDim.Render(" — Batuta elige la IA")
	if m.forced != nil {
		mode = stManual.Render("manual: ") + providerStyle(m.forced.String()).Render(m.forced.String())
	}
	left.WriteString(stDim.Render(pad("Modo", 14)) + mode + "\n")
	left.WriteString(stDim.Render(pad("Carpeta", 14)) + prettyDir(m.app.WorkDir) + "\n")
	if q := m.quotaBadge(); q != "" {
		left.WriteString(stDim.Render(pad("Cuota", 14)) + q + "\n")
	}
	conv := stDim.Render("nueva")
	if m.conv != nil && !m.conv.Empty() {
		conv = "«" + truncate(m.conv.Title, 40) + "»" + stDim.Render(fmt.Sprintf(" · %d mensajes", len(m.conv.Turns)))
	}
	left.WriteString(stDim.Render(pad("Conversación", 14)) + conv + "\n\n")
	left.WriteString(stUser.Render("/") + stDim.Render(" comandos · ") + stUser.Render("@") + stDim.Render(" elegir IA · ") +
		stUser.Render("/plan") + stDim.Render(" trabajos grandes · Esc cancelar"))

	inner := width - 4 // borde + padding
	lg := logo()
	leftW := inner - lipgloss.Width(lg) - 2
	body := lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(leftW).Render(left.String()),
		lipgloss.NewStyle().PaddingLeft(2).Render(lg),
	)
	card := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).
		Padding(0, 1).Width(width - 2).Render(body)
	return card + "\n"
}

// modelRank ordena de más a menos potente.
func modelRank(m string) int {
	for i, k := range []string{"opus", "sonnet", "haiku", "flash-high", "flash-medium", "flash-low"} {
		if m == k {
			return i
		}
	}
	return 99
}

// shortModel: "gemini-3.8-flash-medium" → "flash-medium".
func shortModel(m string) string {
	if i := strings.Index(m, "flash-"); i >= 0 {
		return m[i:]
	}
	if m == "" {
		return "por defecto"
	}
	return m
}

// prettyDir: /home/x/Projects/A → ~/Projects/A.
func prettyDir(dir string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rel, err := filepath.Rel(home, dir); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join("~", rel)
		}
	}
	return dir
}

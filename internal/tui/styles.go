package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Paleta: un acento propio de Batuta + un color por proveedor.
var (
	colAccent = lipgloss.AdaptiveColor{Light: "#7C3AED", Dark: "#A78BFA"} // violeta batuta
	colClaude = lipgloss.AdaptiveColor{Light: "#C2410C", Dark: "#FB923C"} // naranja
	colAgy    = lipgloss.AdaptiveColor{Light: "#1D4ED8", Dark: "#60A5FA"} // azul
	colDim    = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#9CA3AF"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	colErr    = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
	colOK     = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"}

	stTitle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colAccent).Padding(0, 1)
	stDim    = lipgloss.NewStyle().Foreground(colDim)
	stUser   = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	stWarn   = lipgloss.NewStyle().Foreground(colWarn)
	stErr    = lipgloss.NewStyle().Foreground(colErr)
	stOK     = lipgloss.NewStyle().Foreground(colOK)
	stBold   = lipgloss.NewStyle().Bold(true)
	stManual = lipgloss.NewStyle().Bold(true).Foreground(colWarn)
	stInput  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Padding(0, 1)
	stInputB = stInput.BorderForeground(colDim) // mientras una IA trabaja

	// Barra de estado
	stBadgeAuto   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colOKBg).Padding(0, 1)
	stBadgeManual = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colWarnBg).Padding(0, 1)

	stBadgeEdit     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colAccent).Padding(0, 1)
	stBadgeEditRisk = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colErrBg).Padding(0, 1)

	// Respuesta en vivo: con una barra a la izquierda, como una cita
	stLive = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, false, true).
		BorderForeground(colAccent).PaddingLeft(1).MarginLeft(1)

	stAttach = lipgloss.NewStyle().Foreground(colAccent)

	stLight = lipgloss.NewStyle().Foreground(colOK)

	// Panel del plan
	stPlan = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Padding(0, 1)

	// Menú de / y @
	stMenu   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colDim).Padding(0, 1)
	stSug    = lipgloss.NewStyle().Foreground(colAccent)
	stSugSel = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colAccent)
)

var (
	colOKBg   = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#16A34A"}
	colWarnBg = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#D97706"}
	colErrBg  = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#DC2626"}
)

// providerStyle colorea el nombre de un destino según su proveedor.
func providerStyle(target string) lipgloss.Style {
	switch {
	case strings.HasPrefix(target, "claude"):
		return lipgloss.NewStyle().Bold(true).Foreground(colClaude)
	case strings.HasPrefix(target, "agy"):
		return lipgloss.NewStyle().Bold(true).Foreground(colAgy)
	default:
		return stBold
	}
}

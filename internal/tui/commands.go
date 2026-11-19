package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/Miguelas00/FusionIA/internal/config"
)

// command es un comando con barra (/usar, /auto...). Nombres en español
// con alias en inglés para quien venga de Claude Code o agy.
type command struct {
	names []string
	args  string
	help  string
}

var commands = []command{
	{[]string{"ayuda", "help", "?"}, "", "muestra esta ayuda"},
	{[]string{"auto"}, "", "modo automático: Batuta elige la IA (por defecto)"},
	{[]string{"usar", "use", "model", "provider"}, "<proveedor[:modelo]>", "modo manual: fija una IA para los siguientes mensajes"},
	{[]string{"modelos", "models"}, "", "lista las IAs y modelos disponibles"},
	{[]string{"ruta", "route"}, "<texto>", "qué IA elegiría para ese texto (no gasta cuota)"},
	{[]string{"uso", "usage"}, "", "tokens gastados en esta sesión por IA"},
	{[]string{"cuota", "quota"}, "", "IAs marcadas sin cuota"},
	{[]string{"limpiar", "clear"}, "", "limpia la pantalla"},
	{[]string{"salir", "quit", "exit"}, "", "cierra Batuta"},
}

// parseCommand separa "/nombre argumentos". ok=false si no es un comando.
func parseCommand(input string) (name, arg string, ok bool) {
	input = strings.TrimSpace(input)
	if !strings.HasPrefix(input, "/") || len(input) < 2 {
		return "", "", false
	}
	name, arg, _ = strings.Cut(input[1:], " ")
	return strings.ToLower(name), strings.TrimSpace(arg), true
}

// canonical devuelve el nombre principal de un comando (o "" si no existe).
func canonical(name string) string {
	for _, c := range commands {
		for _, n := range c.names {
			if n == name {
				return c.names[0]
			}
		}
	}
	return ""
}

func helpText() string {
	var b strings.Builder
	b.WriteString(stBold.Render("Cómo se usa") + "\n")
	b.WriteString("  Escribe lo que necesites y pulsa Enter: Batuta elige la mejor IA y te dice por qué.\n")
	b.WriteString("  " + stUser.Render("@claude:opus …") + " al principio del mensaje fuerza una IA solo para ese mensaje.\n\n")
	b.WriteString(stBold.Render("Comandos") + "\n")
	for _, c := range commands {
		name := "/" + c.names[0]
		if c.args != "" {
			name += " " + c.args
		}
		alias := ""
		if len(c.names) > 1 {
			alias = stDim.Render("  (" + "/" + strings.Join(c.names[1:], ", /") + ")")
		}
		fmt.Fprintf(&b, "  %s %s%s\n", stUser.Render(pad(name, 28)), c.help, alias)
	}
	b.WriteString("\n" + stBold.Render("Teclas") + "\n")
	b.WriteString("  Enter enviar · Alt+Enter o Ctrl+J nueva línea · ↑ mensaje anterior\n")
	b.WriteString("  Esc o Ctrl+C cancelar la tarea en curso · Ctrl+C con la caja vacía salir")
	return b.String()
}

// parseForced valida el argumento de /usar contra las IAs instaladas.
func parseForced(arg string, installed map[string]bool, disabled []string) (*config.Target, error) {
	if arg == "" {
		return nil, fmt.Errorf("indica la IA: /usar claude:opus, /usar agy:gemini-3.8-flash-high…")
	}
	t, err := config.ParseTarget(strings.TrimPrefix(arg, "@"))
	if err != nil {
		return nil, err
	}
	ok, known := installed[t.Provider]
	if !known {
		names := make([]string, 0, len(installed))
		for n := range installed {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("no conozco %q (disponibles: %s)", t.Provider, strings.Join(names, ", "))
	}
	if !ok {
		return nil, fmt.Errorf("%s no está disponible (no instalado, sin sesión o no usa tu suscripción)", t.Provider)
	}
	for _, d := range disabled {
		if d == t.String() || d == t.Provider {
			return nil, fmt.Errorf("%s está desactivado en tu config (sin cuota en nuestro plan); usa enabled: [%s] para reactivarlo", t, t)
		}
	}
	return &t, nil
}

// pad rellena con espacios ANTES de aplicar estilos (los códigos de color
// confunden a %-Ns).
func pad(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

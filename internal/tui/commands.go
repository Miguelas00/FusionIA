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
	{[]string{"ayuda", "help", "?"}, "", "muestra la ayuda"},
	{[]string{"usar", "use", "model", "provider"}, "<ia>", "fija una IA para los siguientes mensajes (modo manual)"},
	{[]string{"auto"}, "", "vuelve al modo automático: Batuta elige la IA"},
	{[]string{"plan"}, "<petición>", "divide un trabajo grande en pasos y reparte las IAs (lo apruebas antes)"},
	{[]string{"flujo", "flow"}, "<nombre> <petición>", "ejecuta un flujo de varios pasos: memoria, investigar, programar…"},
	{[]string{"nueva", "new"}, "", "empieza una conversación nueva"},
	{[]string{"reanudar", "resume"}, "<conversación>", "retoma una conversación guardada"},
	{[]string{"editar", "edit"}, "[on|off]", "activa/desactiva que la IA edite archivos (con git: foto de seguridad)"},
	{[]string{"diff"}, "", "muestra lo que cambió la última edición"},
	{[]string{"deshacer", "undo"}, "", "deshace la última edición de la IA (vuelve a la foto de antes)"},
	{[]string{"verificar", "verify", "test"}, "", "compila y pasa los tests del proyecto"},
	{[]string{"recompilar", "rebuild"}, "", "recompila Batuta y se reinicia con la versión nueva"},
	{[]string{"adjuntar", "attach", "add"}, "<archivo>", "adjunta un archivo a tu próximo mensaje (la IA lo lee del disco)"},
	{[]string{"quitar", "detach"}, "", "quita los archivos adjuntos pendientes"},
	{[]string{"modelos", "models"}, "", "lista las IAs y modelos disponibles"},
	{[]string{"ruta", "route"}, "<texto>", "qué IA elegiría para ese texto (no gasta cuota)"},
	{[]string{"uso", "usage"}, "", "tokens gastados en esta sesión por IA"},
	{[]string{"cuota", "quota"}, "", "IAs marcadas sin cuota"},
	{[]string{"limpiar", "clear"}, "", "limpia la pantalla y empieza una conversación nueva"},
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

// findCommand busca un comando por nombre o alias.
func findCommand(name string) (command, bool) {
	for _, c := range commands {
		for _, n := range c.names {
			if n == name {
				return c, true
			}
		}
	}
	return command{}, false
}

// canonical devuelve el nombre principal de un comando (o "" si no existe).
func canonical(name string) string {
	if c, ok := findCommand(name); ok {
		return c.names[0]
	}
	return ""
}

func helpText() string {
	var b strings.Builder
	b.WriteString(stBold.Render("Cómo se usa") + "\n")
	b.WriteString("  Escribe lo que necesites y pulsa Enter: Batuta elige la mejor IA y te dice por qué.\n")
	b.WriteString("  La conversación se recuerda: puedes decir \"ahora hazlo más corto\" y sigue con la misma IA.\n")
	b.WriteString("  " + stUser.Render("@claude:opus …") + " al principio de un mensaje elige la IA solo para ese mensaje.\n")
	b.WriteString("  " + stUser.Render("/adjuntar") + " añade archivos (enunciados, apuntes, código…) a tu próximo mensaje.\n")
	b.WriteString("  " + stUser.Render("/flujo memoria …") + " o " + stUser.Render("/plan …") + " para trabajos grandes: varias IAs, cada una en lo suyo.\n\n")
	b.WriteString(stBold.Render("Comandos") + stDim.Render("  (escribe / para verlos en un menú)") + "\n")
	for _, c := range commands {
		name := "/" + c.names[0]
		if c.args != "" {
			name += " " + c.args
		}
		alias := ""
		if len(c.names) > 1 {
			alias = stDim.Render("  /" + strings.Join(c.names[1:], " /"))
		}
		fmt.Fprintf(&b, "  %s %s%s\n", stUser.Render(pad(name, 26)), c.help, alias)
	}
	b.WriteString("\n" + stBold.Render("Teclas") + "\n")
	b.WriteString("  Enter enviar · Alt+Enter o Ctrl+J nueva línea · ↑↓ menú o mensajes anteriores · Tab completar\n")
	b.WriteString("  Esc cancelar la tarea o cerrar el menú · Ctrl+C con la caja vacía salir")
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

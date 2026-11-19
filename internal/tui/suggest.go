package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/conversation"
	"github.com/Miguelas00/FusionIA/internal/orchestrator"
)

// suggestion es una fila del menú que aparece al escribir "/" o "@".
type suggestion struct {
	label string // lo que se ve
	desc  string // explicación en gris
	fill  string // texto que se pone en la caja al elegirla
	run   bool   // Enter la ejecuta directamente (si no, solo completa)
}

const maxSuggestions = 7

// suggestionsFor calcula el menú según lo escrito.
// sugCtx es lo que hace falta para calcular los menús.
type sugCtx struct {
	targets []config.Target
	recent  []conversation.Summary
	workDir string
	flows   []orchestrator.Flow
}

func suggestionsFor(value string, c sugCtx) []suggestion {
	targets, recent, workDir := c.targets, c.recent, c.workDir
	if strings.Contains(value, "\n") {
		return nil
	}
	switch {
	case strings.HasPrefix(value, "/") && !strings.Contains(value, " "):
		return commandSuggestions(strings.ToLower(value[1:]))
	case strings.HasPrefix(value, "/"):
		name, arg, _ := strings.Cut(value[1:], " ")
		switch canonical(strings.ToLower(name)) {
		case "usar":
			return targetSuggestions(arg, targets, "/usar ", true)
		case "reanudar":
			return conversationSuggestions(arg, recent)
		case "adjuntar":
			return pathSuggestions(arg, workDir)
		case "flujo":
			if !strings.Contains(arg, " ") {
				return flowSuggestions(arg, c.flows)
			}
		}
	case strings.HasPrefix(value, "@") && !strings.Contains(value, " "):
		return targetSuggestions(value[1:], targets, "@", false)
	}
	return nil
}

func commandSuggestions(prefix string) []suggestion {
	var out []suggestion
	for _, c := range commands {
		match := false
		for _, n := range c.names {
			if strings.HasPrefix(n, prefix) {
				match = true
				break
			}
		}
		if !match {
			continue
		}
		label := "/" + c.names[0]
		fill := label
		if c.args != "" {
			label += " " + c.args
			fill += " "
		}
		out = append(out, suggestion{label: label, desc: c.help, fill: fill, run: c.args == ""})
	}
	return out
}

func targetSuggestions(filter string, targets []config.Target, prefix string, run bool) []suggestion {
	filter = strings.ToLower(strings.TrimSpace(filter))
	var out []suggestion
	for _, t := range targets {
		if filter != "" && !strings.Contains(t.String(), filter) {
			continue
		}
		fill := prefix + t.String()
		if !run {
			fill += " "
		}
		out = append(out, suggestion{label: t.String(), desc: targetDesc(t), fill: fill, run: run})
	}
	return out
}

// targetDesc describe brevemente cada IA para el menú.
func targetDesc(t config.Target) string {
	switch {
	case t.Provider == "claude" && t.Model == "opus":
		return "Claude Opus · el mejor redactando y planificando (gasta más cuota)"
	case t.Provider == "claude" && t.Model == "sonnet":
		return "Claude Sonnet · programar y redactar"
	case t.Provider == "claude" && t.Model == "haiku":
		return "Claude Haiku · rápido y barato"
	case strings.HasSuffix(t.Model, "flash-high"):
		return "Gemini Flash High · revisar, documentos enormes (cuota de sobra)"
	case strings.HasSuffix(t.Model, "flash-medium"):
		return "Gemini Flash Medium · leer, resumir, uso general (cuota de sobra)"
	case strings.HasSuffix(t.Model, "flash-low"):
		return "Gemini Flash Low · preguntas cortas (cuota de sobra)"
	}
	return t.Provider
}

func conversationSuggestions(filter string, recent []conversation.Summary) []suggestion {
	filter = strings.ToLower(strings.TrimSpace(filter))
	var out []suggestion
	for _, c := range recent {
		if filter != "" && !strings.Contains(strings.ToLower(c.Title), filter) && !strings.HasPrefix(c.ID, filter) {
			continue
		}
		out = append(out, suggestion{
			label: c.Title,
			desc:  fmt.Sprintf("%s · %d mensajes", ago(c.Updated), c.Turns),
			fill:  "/reanudar " + c.ID,
			run:   true,
		})
	}
	if len(out) == 0 && filter == "" {
		out = append(out, suggestion{label: "(no hay conversaciones guardadas en esta carpeta)", fill: "/reanudar "})
	}
	return out
}

// ago: "hace 5 min", "hace 2 h", "ayer", "12/11".
func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "ahora mismo"
	case d < time.Hour:
		return fmt.Sprintf("hace %d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("hace %d h", int(d.Hours()))
	case d < 48*time.Hour:
		return "ayer"
	default:
		return t.Local().Format("02/01")
	}
}

// pathSuggestions navega por carpetas para /adjuntar: las carpetas se abren
// (Enter entra en ellas) y los archivos se adjuntan.
func pathSuggestions(arg, workDir string) []suggestion {
	dirPart, prefix := "", arg
	if i := strings.LastIndex(arg, "/"); i >= 0 {
		dirPart, prefix = arg[:i+1], arg[i+1:]
	}
	dir := ExpandPath(dirPart, workDir)
	if dirPart == "" {
		dir = workDir
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var dirs, files []suggestion
	low := strings.ToLower(prefix)
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".") {
			continue // ocultos solo si se piden
		}
		if !strings.HasPrefix(strings.ToLower(name), low) {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(dir, name)); err == nil {
				isDir = st.IsDir()
			}
		}
		if isDir {
			dirs = append(dirs, suggestion{label: name + "/", desc: "carpeta", fill: "/adjuntar " + dirPart + name + "/"})
			continue
		}
		desc := ""
		if info, err := e.Info(); err == nil {
			desc = humanSize(info.Size())
		}
		files = append(files, suggestion{label: name, desc: desc, fill: "/adjuntar " + dirPart + name, run: true})
	}
	out := append(dirs, files...)
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

// ExpandPath resuelve "~/" y rutas relativas a la carpeta de trabajo.
func ExpandPath(p, workDir string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(workDir, p)
	}
	return p
}

func humanSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
	}
}

func flowSuggestions(filter string, flows []orchestrator.Flow) []suggestion {
	var out []suggestion
	for _, f := range flows {
		if !strings.HasPrefix(f.Name, strings.ToLower(filter)) {
			continue
		}
		out = append(out, suggestion{label: f.Name, desc: f.Description, fill: "/flujo " + f.Name + " "})
	}
	return out
}

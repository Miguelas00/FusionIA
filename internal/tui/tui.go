// Package tui es la interfaz interactiva de Batuta, al estilo de Claude Code:
// la conversación se imprime en el historial normal de la terminal (se puede
// hacer scroll y copiar con el ratón, y queda al salir) y abajo hay una zona
// fija con el estado, la caja de texto y la ayuda.
package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"

	"github.com/Miguelas00/FusionIA/internal/app"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/runner"
)

// taskTimeout: tiempo máximo por intento dentro de la TUI.
const taskTimeout = 15 * time.Minute

// Run arranca la interfaz.
func Run(a *app.App) error {
	style := "dark"
	if !lipgloss.HasDarkBackground() { // se consulta ANTES de arrancar Bubble Tea
		style = "light"
	}
	b := &bridge{}
	m := newModel(a, style, b)
	p := tea.NewProgram(m)
	b.p = p
	_, err := p.Run()
	return err
}

// bridge permite que la goroutine de una tarea mande mensajes a la TUI.
type bridge struct{ p *tea.Program }

func (b *bridge) send(msg tea.Msg) {
	if b != nil && b.p != nil {
		b.p.Send(msg)
	}
}

// --- mensajes ---

type resultMsg struct {
	res *runner.Result
	err error
}

type fallbackMsg struct{ text string }

type modelsMsg struct{ text string }

// --- modelo ---

type model struct {
	app    *app.App
	bridge *bridge
	width  int

	input textarea.Model
	spin  spinner.Model

	mdStyle string
	md      *glamour.TermRenderer
	mdWidth int

	forced *config.Target // nil = automático

	busy       bool
	busyTarget string
	started    time.Time
	cancel     context.CancelFunc

	sessionTokens int
	byTarget      map[string]int
	calls         int

	history []string
	histIdx int
}

func newModel(a *app.App, mdStyle string, b *bridge) model {
	ta := textarea.New()
	ta.Placeholder = "Escribe tu petición… (/ayuda para ver comandos)"
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetHeight(3)
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.FocusedStyle.Placeholder = stDim
	ta.BlurredStyle.Placeholder = stDim
	ta.KeyMap.InsertNewline.SetKeys("alt+enter", "ctrl+j")
	ta.Focus()

	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(lipgloss.NewStyle().Foreground(colAccent)))

	return model{
		app: a, bridge: b, input: ta, spin: sp, mdStyle: mdStyle,
		byTarget: map[string]int{}, width: 80,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, tea.Println(m.welcome()))
}

func (m model) welcome() string {
	var provs []string
	for _, name := range app.ProviderOrder {
		if m.app.Router.Installed[name] {
			provs = append(provs, stOK.Render("✓ ")+providerStyle(name).Render(name))
		} else {
			provs = append(provs, stErr.Render("✗ ")+stDim.Render(name))
		}
	}
	return stTitle.Render("♪ Batuta") + "  " + stDim.Render("dirige tus IAs · solo vuestras suscripciones, nunca APIs de pago") + "\n" +
		"  " + strings.Join(provs, "   ") + "\n" +
		stDim.Render("  Escribe lo que necesites: Batuta elige la IA y te explica por qué. /ayuda para ver los comandos.") + "\n"
}

// --- actualización ---

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.input.SetWidth(max(20, msg.Width-4))
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case spinner.TickMsg:
		if !m.busy {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case fallbackMsg:
		m.busyTarget = "" // el siguiente destino lo dirá el resultado
		return m, tea.Println(m.wrap(stWarn.Render("  ⚠ " + msg.text)))

	case modelsMsg:
		return m, tea.Println(msg.text)

	case resultMsg:
		return m.handleResult(msg)
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c":
		if m.busy {
			m.cancel()
			return m, nil
		}
		if strings.TrimSpace(m.input.Value()) != "" {
			m.input.Reset()
			return m, nil
		}
		return m, tea.Quit
	case "esc":
		if m.busy {
			m.cancel()
		}
		return m, nil
	case "up":
		// Historial solo si la caja está vacía o ya estamos navegándolo.
		if len(m.history) > 0 && (m.input.Value() == "" || m.histIdx < len(m.history)) && m.input.Line() == 0 {
			if m.histIdx > 0 {
				m.histIdx--
			}
			m.input.SetValue(m.history[m.histIdx])
			return m, nil
		}
	case "down":
		if m.histIdx < len(m.history) && m.input.Line() == m.input.LineCount()-1 {
			m.histIdx++
			if m.histIdx == len(m.history) {
				m.input.Reset()
			} else {
				m.input.SetValue(m.history[m.histIdx])
			}
			return m, nil
		}
	case "enter":
		text := strings.TrimSpace(m.input.Value())
		if text == "" {
			return m, nil
		}
		if m.busy {
			return m, tea.Println(stDim.Render("  (espera a que termine la tarea actual, o pulsa Esc para cancelarla)"))
		}
		m.input.Reset()
		m.history = append(m.history, text)
		m.histIdx = len(m.history)
		if name, arg, ok := parseCommand(text); ok {
			return m.runCommand(name, arg)
		}
		return m.submit(text)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	return m, cmd
}

// submit decide y lanza una tarea.
func (m model) submit(text string) (tea.Model, tea.Cmd) {
	echo := stUser.Render("› ") + text
	task, err := app.Prepare(text, nil, m.forced)
	if err != nil {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ "+err.Error()) + "\n"))
	}
	d, err := m.app.Decide(task)
	if err != nil {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ "+err.Error()) + "\n"))
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.busy, m.cancel, m.started = true, cancel, time.Now()
	m.busyTarget = d.Chain[0].String()

	a, b := m.app, m.bridge
	run := func() tea.Msg {
		res, err := a.Run(ctx, task, d, app.RunOptions{
			Timeout: taskTimeout,
			OnFallback: func(from config.Target, err error) {
				b.send(fallbackMsg{text: fmt.Sprintf("%s %s → pruebo el siguiente", from, app.FallbackReason(from, err))})
			},
		})
		return resultMsg{res: res, err: err}
	}
	return m, tea.Sequence(tea.Println(m.wrap(echo+"\n"+renderDecision(d))), tea.Batch(run, m.spin.Tick))
}

func (m model) handleResult(r resultMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget = false, ""
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if r.err != nil {
		msg := r.err.Error()
		if strings.Contains(msg, "context canceled") {
			msg = "tarea cancelada"
		}
		return m, tea.Println(m.wrap(stErr.Render("  ✗ "+msg) + "\n"))
	}
	res := r.res
	tokens := res.Usage.Total()
	m.sessionTokens += tokens
	m.byTarget[res.Target.String()] += tokens
	m.calls++

	head := "● " + providerStyle(res.Target.String()).Render(res.Target.String())
	if res.Model != "" && !strings.HasSuffix(res.Target.String(), res.Model) {
		head += stDim.Render(" (" + res.Model + ")")
	}
	meta := stDim.Render(fmt.Sprintf("  %s tokens · %s", thousands(tokens), res.Duration.Round(100*time.Millisecond)))
	return m, tea.Println(head + "\n" + m.markdown(res.Text) + "\n" + meta + "\n")
}

// runCommand ejecuta un comando con barra.
func (m model) runCommand(name, arg string) (tea.Model, tea.Cmd) {
	echo := stDim.Render("› /"+name) + stDim.Render(" "+arg)
	out := func(s string) (tea.Model, tea.Cmd) { return m, tea.Println(m.wrap(echo + "\n" + s + "\n")) }

	switch canonical(name) {
	case "ayuda":
		return out(helpText())
	case "salir":
		return m, tea.Quit
	case "limpiar":
		return m, tea.Sequence(tea.ClearScreen, tea.Println(m.welcome()))
	case "auto":
		m.forced = nil
		return out(stOK.Render("  Modo automático: Batuta elige la IA en cada mensaje."))
	case "usar":
		t, err := parseForced(arg, m.app.Router.Installed, m.app.Cfg.Disabled)
		if err != nil {
			return out(stErr.Render("  ✗ " + err.Error()))
		}
		m.forced = t
		return out(stManual.Render("  Modo manual: ") + providerStyle(t.String()).Render(t.String()) +
			stDim.Render(" responderá a todo hasta que escribas /auto."))
	case "ruta":
		if arg == "" {
			return out(stErr.Render("  ✗ uso: /ruta <texto>"))
		}
		task, err := app.Prepare(arg, nil, m.forced)
		if err != nil {
			return out(stErr.Render("  ✗ " + err.Error()))
		}
		d, err := m.app.Decide(task)
		if err != nil {
			return out(stErr.Render("  ✗ " + err.Error()))
		}
		return out(renderDecision(d))
	case "uso":
		return out(m.usageText())
	case "cuota":
		st, err := m.app.Store.Exhausted()
		if err != nil {
			return out(stErr.Render("  ✗ " + err.Error()))
		}
		if len(st) == 0 {
			return out(stOK.Render("  Todas las IAs tienen cuota disponible."))
		}
		var b strings.Builder
		for _, s := range st {
			fmt.Fprintf(&b, "  %s %s sin cuota hasta las %s\n", stErr.Render("✗"), s.Key, s.Until.Local().Format("15:04"))
		}
		return out(strings.TrimRight(b.String(), "\n"))
	case "modelos":
		a := m.app
		return m, tea.Sequence(tea.Println(echo), func() tea.Msg { return modelsMsg{text: modelsText(a) + "\n"} })
	default:
		return out(stErr.Render("  ✗ comando desconocido: /"+name) + stDim.Render("  (escribe /ayuda)"))
	}
}

func (m model) usageText() string {
	if m.calls == 0 {
		return stDim.Render("  Aún no has gastado nada en esta sesión.")
	}
	keys := make([]string, 0, len(m.byTarget))
	for k := range m.byTarget {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m.byTarget[keys[i]] > m.byTarget[keys[j]] })
	var b strings.Builder
	calls := "llamadas"
	if m.calls == 1 {
		calls = "llamada"
	}
	fmt.Fprintf(&b, "  %s en %d %s\n", stBold.Render(thousands(m.sessionTokens)+" tokens"), m.calls, calls)
	for _, k := range keys {
		fmt.Fprintf(&b, "    %s %s\n", providerStyle(k).Render(pad(k, 32)), thousands(m.byTarget[k]))
	}
	return strings.TrimRight(b.String(), "\n")
}

func modelsText(a *app.App) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var b strings.Builder
	for _, name := range app.ProviderOrder {
		p := a.Providers[name]
		if !a.Router.Installed[name] {
			fmt.Fprintf(&b, "  %s %s %s\n", stErr.Render("✗"), name, stDim.Render("(no disponible)"))
			continue
		}
		fmt.Fprintf(&b, "  %s\n", providerStyle(name).Render(name))
		models, err := p.Models(ctx)
		if err != nil {
			fmt.Fprintf(&b, "    %s\n", stErr.Render(err.Error()))
			continue
		}
		for _, mo := range models {
			id := name + ":" + mo.ID
			note := ""
			for _, d := range a.Cfg.Disabled {
				if d == id {
					note = stDim.Render("  (desactivado)")
				}
			}
			fmt.Fprintf(&b, "    %-32s %s%s\n", id, stDim.Render(mo.Name), note)
		}
	}
	b.WriteString(stDim.Render("  Usa /usar <destino> para fijar uno, o @destino al principio de un mensaje."))
	return b.String()
}

// --- vista ---

func (m model) View() string {
	var status string
	if m.busy {
		target := m.busyTarget
		if target == "" {
			target = "siguiente IA"
		}
		status = m.spin.View() + " " + providerStyle(target).Render(target) +
			stDim.Render(fmt.Sprintf(" trabajando… %s · Esc para cancelar", time.Since(m.started).Round(time.Second)))
	}

	box := stInput
	if m.busy {
		box = stInputB
	}
	input := box.Width(max(20, m.width-2)).Render(m.input.View())

	mode := stOK.Render("auto")
	if m.forced != nil {
		mode = stManual.Render("manual: ") + providerStyle(m.forced.String()).Render(m.forced.String())
	}
	footer := " " + mode + stDim.Render(fmt.Sprintf(" · sesión: %s tokens · Enter enviar · Alt+Enter nueva línea · /ayuda", thousands(m.sessionTokens)))

	parts := []string{}
	if status != "" {
		parts = append(parts, status)
	}
	parts = append(parts, input, footer)
	return strings.Join(parts, "\n")
}

// --- utilidades ---

// wrap ajusta un texto al ancho de la terminal para que nada se corte.
func (m model) wrap(s string) string {
	return lipgloss.NewStyle().Width(max(20, m.width-1)).Render(s)
}

// renderDecision muestra la decisión del router de forma compacta.
func renderDecision(d router.Decision) string {
	if d.Forced {
		return stDim.Render("  ↳ ") + providerStyle(d.Chain[0].String()).Render(d.Chain[0].String()) + stDim.Render(" (elegido por ti)")
	}
	why := router.KindLabel[d.Kind]
	if len(d.Keywords) > 0 {
		why += " · por «" + strings.Join(d.Keywords, "», «") + "»"
	}
	line := stDim.Render("  ↳ ") + providerStyle(d.Chain[0].String()).Render(d.Chain[0].String()) +
		stDim.Render("  "+why+" · regla "+d.Rule)
	if len(d.Chain) > 1 {
		rest := make([]string, len(d.Chain)-1)
		for i, t := range d.Chain[1:] {
			rest[i] = t.String()
		}
		line += "\n" + stDim.Render("    si se agota: "+strings.Join(rest, " → "))
	}
	return line
}

// markdown renderiza la respuesta con Glamour (cacheado por ancho).
func (m *model) markdown(s string) string {
	w := max(40, m.width-4)
	if m.md == nil || m.mdWidth != w {
		r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(m.mdStyle), glamour.WithWordWrap(w))
		if err != nil {
			return s
		}
		m.md, m.mdWidth = r, w
	}
	out, err := m.md.Render(s)
	if err != nil {
		return s
	}
	return strings.Trim(out, "\n")
}

// thousands formatea 12345 → "12.345".
func thousands(n int) string {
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

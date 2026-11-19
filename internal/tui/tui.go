// Package tui es la interfaz interactiva de Batuta, al estilo de Claude Code
// y agy: la conversación se imprime en el historial normal de la terminal
// (scroll y copiar con el ratón, y queda al salir) y abajo del todo hay una
// zona fija con el estado, el menú de comandos y la caja de texto.
package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	"github.com/Miguelas00/FusionIA/internal/conversation"
	"github.com/Miguelas00/FusionIA/internal/gitsafe"
	"github.com/Miguelas00/FusionIA/internal/orchestrator"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/runner"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

// taskTimeout: tiempo máximo por intento dentro de la TUI.
const taskTimeout = 15 * time.Minute

// Options ajusta cómo arranca la TUI.
type Options struct {
	Continue bool // retomar la última conversación de esta carpeta (batuta -c)
}

// Run arranca la interfaz.
func Run(a *app.App, opts Options) error {
	style := "dark"
	if !lipgloss.HasDarkBackground() { // se consulta ANTES de arrancar Bubble Tea
		style = "light"
	}
	convs, err := conversation.OpenStore(usage.DefaultDir())
	if err != nil {
		return err
	}
	b := &bridge{}
	m := newModel(a, style, b, convs)
	if opts.Continue {
		if list, _ := convs.List(a.WorkDir, 1); len(list) > 0 {
			if c, err := convs.Load(list[0].ID); err == nil {
				m.conv, m.lastTarget = c, c.LastTarget()
			}
		}
	}
	p := tea.NewProgram(m)
	b.p = p
	final, err := p.Run()
	if fm, ok := final.(model); ok && fm.restart && err == nil {
		return ErrRestart
	}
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
	task app.Task
	res  *runner.Result
	err  error
	snap *gitsafe.Snapshot // foto de antes de editar (nil si no se editó o no hay git)
}

type fallbackMsg struct{ text string }

// streamMsg: un trozo de respuesta en vivo.
type streamMsg struct {
	target   string
	text     string
	activity string
	step     int // 1..N si viene de un paso de un plan; 0 si es chat normal
}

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

	welcomed bool
	forced   *config.Target // nil = automático

	conv   *conversation.Conversation
	convs  *conversation.Store
	recent []conversation.Summary

	sugs   []suggestion
	sugIdx int

	busy       bool
	busyTarget string
	live       string // respuesta en vivo de la tarea en curso
	activity   string // qué está haciendo la IA ahora
	started    time.Time
	cancel     context.CancelFunc

	sessionTokens int
	byTarget      map[string]int
	calls         int
	lastTarget    string

	history []string
	histIdx int

	attachments []string // rutas absolutas para el próximo mensaje

	claudeLimits *provider.Limits // última cuota conocida de Claude
	confirm      *pendingTask     // tarea cara esperando confirmación

	// Orquestación (fase 3)
	flows        []orchestrator.Flow
	review       *orchestrator.Plan // plan esperando aprobación
	reviewIdx    int
	reviewExpand bool
	flow         *flowRun // plan en ejecución

	// Programar (fase 5): modo editar, deshacer y autocorrección
	edit       bool // la IA puede editar archivos
	inRepo     bool // la carpeta es un repo git (hay red de seguridad)
	undo       []undoEntry
	fix        *fixState
	lastPrompt string
	restart    bool // /recompilar: relanzar Batuta al salir
}

func newModel(a *app.App, mdStyle string, b *bridge, convs *conversation.Store) model {
	ta := textarea.New()
	ta.Placeholder = "Escribe tu petición…   / comandos · @ elegir IA"
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetHeight(1)
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.FocusedStyle.Placeholder = stDim
	ta.BlurredStyle.Placeholder = stDim
	ta.KeyMap.InsertNewline.SetKeys("alt+enter", "ctrl+j")
	ta.Focus()

	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(lipgloss.NewStyle().Foreground(colAccent)))

	flows, _ := orchestrator.LoadFlows(a.WorkDir)
	var limits *provider.Limits
	if a.Store != nil {
		if l, ok := a.Store.Limits("claude"); ok {
			limits = &l
		}
	}
	inRepo := gitsafe.IsRepo(a.WorkDir)
	return model{
		edit: a.Cfg.EditDefault(inRepo), inRepo: inRepo,
		claudeLimits: limits,
		app:          a, bridge: b, input: ta, spin: sp, mdStyle: mdStyle, convs: convs,
		conv: conversation.New(a.WorkDir), byTarget: map[string]int{}, width: 80, flows: flows,
	}
}

func (m model) Init() tea.Cmd { return textarea.Blink }

// --- actualización ---

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.input.SetWidth(max(20, msg.Width-6))
		if !m.welcomed { // la tarjeta se imprime cuando ya sabemos el ancho
			m.welcomed = true
			// Pantalla limpia al entrar (como Claude Code): fuera lo que hubiera antes.
			cmds := []tea.Cmd{tea.ClearScreen, tea.Println(m.welcome())}
			if !m.conv.Empty() {
				cmds = append(cmds, tea.Println(m.transcript()))
			}
			return m, tea.Sequence(cmds...)
		}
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

	case streamMsg:
		if msg.step > 0 && m.flow != nil {
			m.flow.onStream(msg)
			return m, nil
		}
		if msg.target != m.busyTarget { // cambió de IA (fallback): empezar de cero
			m.busyTarget, m.live = msg.target, ""
		}
		if msg.text != "" {
			m.live += msg.text
			m.activity = "escribiendo"
		}
		if msg.activity != "" {
			m.activity = msg.activity
		}
		return m, nil

	case fallbackMsg:
		m.busyTarget, m.live, m.activity = "", "", "" // el siguiente destino lo dirá el resultado
		return m, tea.Println(m.wrap(stWarn.Render("  ⚠ " + msg.text)))

	case modelsMsg:
		return m, tea.Println(msg.text)

	case resultMsg:
		return m.handleResult(msg)
	case editReportMsg:
		return m.handleEditReport(msg)
	case undoDoneMsg:
		return m.handleUndoDone(msg)
	case diffMsg:
		return m.handleDiff(msg)
	case verifyOnlyMsg:
		return m.handleVerifyOnly(msg)
	case rebuildMsg:
		return m.handleRebuild(msg)
	case planReadyMsg:
		return m.handlePlanReady(msg)
	case stepStartMsg:
		return m.handleStepStart(msg)
	case stepDoneMsg:
		return m.handleStepDone(msg)
	case flowDoneMsg:
		return m.handleFlowDone(msg)
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Plan esperando aprobación: las teclas son para la pantalla del plan.
	if m.review != nil {
		return m.handleReviewKey(k)
	}
	if m.confirm != nil {
		return m.handleConfirmKey(k)
	}
	// Menú abierto: las flechas, Tab, Enter y Esc son para el menú.
	if len(m.sugs) > 0 {
		switch k.String() {
		case "up":
			m.sugIdx = (m.sugIdx - 1 + len(m.sugs)) % len(m.sugs)
			return m, nil
		case "down":
			m.sugIdx = (m.sugIdx + 1) % len(m.sugs)
			return m, nil
		case "tab":
			m.setInput(m.sugs[m.sugIdx].fill)
			return m, nil
		case "enter":
			s := m.sugs[m.sugIdx]
			m.setInput(s.fill)
			if !s.run {
				return m, nil
			}
			return m.handleEnter()
		case "esc":
			m.setInput("")
			return m, nil
		}
	}

	switch k.String() {
	case "ctrl+c":
		if m.busy {
			m.cancel()
			return m, nil
		}
		if strings.TrimSpace(m.input.Value()) != "" {
			m.setInput("")
			return m, nil
		}
		return m, tea.Quit
	case "esc":
		if m.busy {
			m.cancel()
		}
		return m, nil
	case "up":
		if len(m.history) > 0 && m.input.Line() == 0 && (m.input.Value() == "" || m.histIdx < len(m.history)) {
			if m.histIdx > 0 {
				m.histIdx--
			}
			m.setInput(m.history[m.histIdx])
			return m, nil
		}
	case "down":
		if m.histIdx < len(m.history) && m.input.Line() == m.input.LineCount()-1 {
			m.histIdx++
			if m.histIdx == len(m.history) {
				m.setInput("")
			} else {
				m.setInput(m.history[m.histIdx])
			}
			return m, nil
		}
	case "enter":
		return m.handleEnter()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	m.afterInputChange()
	return m, cmd
}

// setInput cambia el texto de la caja y recalcula menú y altura.
func (m *model) setInput(s string) {
	m.input.SetValue(s)
	m.input.CursorEnd()
	m.afterInputChange()
}

func (m *model) afterInputChange() {
	v := m.input.Value()
	if strings.HasPrefix(v, "/") {
		if name, _, _ := strings.Cut(v[1:], " "); canonical(strings.ToLower(name)) == "reanudar" && m.convs != nil {
			m.recent, _ = m.convs.List(m.app.WorkDir, 20)
		}
	}
	prev := len(m.sugs)
	m.sugs = suggestionsFor(v, sugCtx{targets: m.app.Targets(), recent: m.recent, workDir: m.app.WorkDir, flows: m.flows})
	if len(m.sugs) != prev || m.sugIdx >= len(m.sugs) {
		m.sugIdx = 0
	}
	// La caja crece con el texto (hasta 8 líneas), como en Claude Code.
	m.input.SetHeight(min(max(m.input.LineCount(), 1), 8))
}

func (m model) handleEnter() (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(m.input.Value())
	if text == "" {
		return m, nil
	}
	if m.busy {
		return m, tea.Println(stDim.Render("  (espera a que termine la tarea actual, o pulsa Esc para cancelarla)"))
	}
	m.setInput("")
	m.history = append(m.history, text)
	m.histIdx = len(m.history)
	if name, arg, ok := parseCommand(text); ok {
		return m.runCommand(name, arg)
	}
	return m.submit(text)
}

// submit decide y lanza una tarea, con la memoria de la conversación.
func (m model) submit(text string) (tea.Model, tea.Cmd) {
	echo := "\n" + stUser.Render("› ") + text
	if len(m.attachments) > 0 {
		echo += "\n" + stDim.Render("  📎 "+attachmentNames(m.attachments))
	}
	task, err := app.Prepare(text, m.attachments, m.forced)
	if err != nil {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ "+err.Error()) + "\n"))
	}
	m.attachments = nil // van con este mensaje; la IA los recuerda en su sesión
	task.AllowEdits = m.edit
	m.lastPrompt = task.Prompt
	if last := m.conv.LastTarget(); last != "" {
		if t, err := config.ParseTarget(last); err == nil {
			task.Prefer = &t
		}
	}
	d, err := m.app.Decide(task)
	if err != nil {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ "+err.Error()) + "\n"))
	}
	task.Light = app.LightForChat(d, task) && m.app.Cfg.LightModeOn()

	dec := renderDecision(d)
	if task.Light {
		dec += stDim.Render("  · ") + stLight.Render("⚡ ligero")
	}
	// ¿Tarea cara de Claude? Preguntar antes de gastar.
	if t0 := d.Chain[0]; usage.IsClaude(t0) && m.app.Store != nil && m.app.Cfg.WarnAt() > 0 {
		if est := m.app.Store.EstimateTask(t0, task.Light, d.InputTokens); est >= m.app.Cfg.WarnAt() {
			m.confirm = &pendingTask{task: task, d: d, est: est}
			return m, tea.Println(m.wrap(echo + "\n" + dec))
		}
	}
	return m.launch(task, d, echo+"\n"+dec)
}

// pendingTask: tarea cara esperando confirmación.
type pendingTask struct {
	task app.Task
	d    router.Decision
	est  int
}

// launch ejecuta una tarea ya decidida (con la memoria de la conversación).
func (m model) launch(task app.Task, d router.Decision, header string) (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	m.busy, m.cancel, m.started = true, cancel, time.Now()
	m.busyTarget, m.live, m.activity = d.Chain[0].String(), "", "pensando"

	a, b, conv := m.app, m.bridge, m.conv
	wantSnap := task.AllowEdits && m.inRepo
	var reuse *gitsafe.Snapshot
	if m.fix != nil {
		reuse = m.fix.snap
	}
	run := func() tea.Msg {
		var snap *gitsafe.Snapshot
		if wantSnap { // la foto de seguridad, ANTES de que la IA toque nada
			if reuse != nil {
				snap = reuse
			} else if s, err := gitsafe.Take(a.WorkDir); err == nil {
				snap = &s
			}
		}
		res, err := a.Run(ctx, task, d, app.RunOptions{
			Timeout: taskTimeout,
			OnFallback: func(from config.Target, err error) {
				b.send(fallbackMsg{text: fmt.Sprintf("%s %s → pruebo el siguiente", from, app.FallbackReason(from, err))})
			},
			OnEvent: func(t config.Target, e provider.Event) {
				b.send(streamMsg{target: t.String(), text: e.Text, activity: e.Activity})
			},
			// Memoria: cada IA continúa su sesión y recibe solo lo que se perdió.
			Before: func(t config.Target, req *provider.Request) {
				req.SessionID = conv.SessionFor(t.Provider)
				req.Prompt = conv.ContextFor(t.Provider) + req.Prompt
			},
		})
		return resultMsg{task: task, res: res, err: err, snap: snap}
	}
	if header == "" {
		return m, tea.Batch(run, m.spin.Tick)
	}
	return m, tea.Sequence(tea.Println(m.wrap(header)), tea.Batch(run, m.spin.Tick))
}

// handleConfirmKey: Enter sigue, g lo hace con Gemini, Esc cancela.
func (m model) handleConfirmKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.confirm
	switch k.String() {
	case "enter", "s":
		m.confirm = nil
		return m.launch(p.task, p.d, "")
	case "g":
		m.confirm = nil
		for _, t := range m.rankedTargets() {
			if !usage.IsClaude(t) {
				p.d = router.Decision{Kind: p.d.Kind, Rule: "elegida por ti", Forced: true, Chain: []config.Target{t}}
				p.task.Light = false
				return m.launch(p.task, p.d, stDim.Render("  ↳ cambiado a ")+providerStyle(t.String()).Render(t.String()))
			}
		}
		return m, tea.Println(stErr.Render("  ✗ no hay ninguna IA de Gemini disponible"))
	case "esc", "ctrl+c", "n":
		m.confirm = nil
		return m, tea.Println(stDim.Render("  Cancelado: no se ha gastado nada."))
	}
	return m, nil
}

func (m model) confirmView(w int) string {
	p := m.confirm
	t := p.d.Chain[0].String()
	lines := []string{
		stWarn.Render("⚠ Tarea cara: ") + "irá a " + providerStyle(t).Render(t) +
			" y gastará unos " + stBold.Render(thousands(p.est)+" tokens") + " de tu cuota de Claude",
	}
	if q := m.quotaBadge(); q != "" {
		lines = append(lines, stDim.Render("  Ahora mismo: ")+q)
	}
	lines = append(lines, "",
		stUser.Render("Enter")+stDim.Render(" seguir · ")+stUser.Render("g")+stDim.Render(" hacerla con Gemini (cuota de sobra) · ")+
			stUser.Render("Esc")+stDim.Render(" cancelar")+stDim.Render("   (umbral: aviso_tokens en la config)"))
	return stPlan.BorderForeground(colWarn).Width(w - 2).Render(strings.Join(lines, "\n"))
}

func (m model) handleResult(r resultMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.live, m.activity = false, "", "", ""
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if r.err != nil {
		m.fix = nil
		msg := r.err.Error()
		if strings.Contains(msg, "context canceled") {
			msg = "tarea cancelada"
		}
		return m, tea.Println(m.wrap(stErr.Render("  ✗ "+msg) + "\n"))
	}
	res := r.res
	if res.Limits != nil && res.Target.Provider == "claude" {
		m.claudeLimits = res.Limits
	}
	tokens := res.Usage.Total()
	m.sessionTokens += tokens
	m.byTarget[res.Target.String()] += tokens
	m.calls++
	m.lastTarget = res.Target.String()

	userText := r.task.Prompt
	if len(r.task.Files) > 0 {
		userText += "\n[adjuntos: " + attachmentNames(r.task.Files) + "]"
	}
	m.conv.AddExchange(userText, res.Text, res.Target.String(), res.Target.Provider, res.SessionID, tokens)
	var warn string
	if m.convs != nil {
		if err := m.convs.Save(m.conv); err != nil {
			warn = "\n" + stWarn.Render("  ⚠ no se pudo guardar la conversación: "+err.Error())
		}
	}

	head := stDim.Render("● ") + providerStyle(res.Target.String()).Render(res.Target.String())
	if res.Model != "" && !strings.HasSuffix(res.Target.String(), res.Model) {
		head += stDim.Render(" (" + res.Model + ")")
	}
	meta := stDim.Render(fmt.Sprintf("  %s tokens · %s", thousands(tokens), res.Duration.Round(100*time.Millisecond)))
	printed := tea.Println(head + "\n" + m.markdown(res.Text) + "\n" + meta + warn)
	if r.task.AllowEdits && r.snap != nil {
		return m.checkEdits(r.snap, printed) // qué cambió y ¿sigue funcionando?
	}
	m.fix = nil
	return m, printed
}

// runCommand ejecuta un comando con barra.
func (m model) runCommand(name, arg string) (tea.Model, tea.Cmd) {
	echo := "\n" + stDim.Render("› /"+name+" "+arg)
	out := func(s string) (tea.Model, tea.Cmd) { return m, tea.Println(m.wrap(echo + "\n" + s)) }

	switch canonical(name) {
	case "ayuda":
		return out(helpText())
	case "salir":
		return m, tea.Quit
	case "limpiar":
		m.conv, m.lastTarget = conversation.New(m.app.WorkDir), ""
		return m, tea.Sequence(tea.ClearScreen, tea.Println(m.welcome()))
	case "nueva":
		m.conv, m.lastTarget = conversation.New(m.app.WorkDir), ""
		return out(stOK.Render("  Conversación nueva. La anterior queda guardada (/reanudar para volver)."))
	case "reanudar":
		if arg == "" {
			return out(stDim.Render("  Escribe /reanudar y elige una conversación del menú."))
		}
		c, err := m.convs.Load(arg)
		if err != nil {
			return out(stErr.Render("  ✗ no encuentro esa conversación"))
		}
		m.conv, m.lastTarget = c, c.LastTarget()
		return m, tea.Println(m.wrap(echo) + "\n" + m.transcript())
	case "flujo":
		name, goal, _ := strings.Cut(arg, " ")
		if name == "" {
			return out(stDim.Render("  Escribe /flujo y elige uno del menú: ") + flowNames(m.flows))
		}
		return m.startFlow(name, strings.TrimSpace(goal))
	case "plan":
		return m.startAutoPlan(arg)
	case "adjuntar":
		if arg == "" {
			return out(stDim.Render("  Escribe /adjuntar y elige un archivo del menú (o escribe su ruta)."))
		}
		p := ExpandPath(arg, m.app.WorkDir)
		st, err := os.Stat(p)
		if err != nil {
			return out(stErr.Render("  ✗ no encuentro ese archivo: " + arg))
		}
		if st.IsDir() {
			return out(stErr.Render("  ✗ es una carpeta: elige un archivo de dentro"))
		}
		if !slices.Contains(m.attachments, p) {
			m.attachments = append(m.attachments, p)
		}
		return out(stOK.Render("  📎 Adjuntado: ") + filepath.Base(p) + stDim.Render(" ("+humanSize(st.Size())+") · se enviará con tu próximo mensaje"))
	case "quitar":
		if len(m.attachments) == 0 {
			return out(stDim.Render("  No hay archivos adjuntos."))
		}
		m.attachments = nil
		return out(stOK.Render("  Adjuntos quitados."))
	case "editar":
		switch strings.ToLower(arg) {
		case "", "toggle":
			m.edit = !m.edit
		case "on", "si", "sí", "activar", "1":
			m.edit = true
		case "off", "no", "desactivar", "0":
			m.edit = false
		default:
			return out(stErr.Render("  ✗ uso: /editar [on|off]"))
		}
		return out(m.editStateText())
	case "deshacer":
		if len(m.undo) == 0 {
			return out(stDim.Render("  No hay ediciones que deshacer en esta sesión."))
		}
		m = m.startBusy("deshaciendo")
		return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(m.undoCmd(), m.spin.Tick))
	case "diff":
		if len(m.undo) == 0 {
			return out(stDim.Render("  No hay ediciones recientes. (Con git: `git diff` enseña lo no commiteado.)"))
		}
		m = m.startBusy("calculando diff")
		return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(m.diffCmd(), m.spin.Tick))
	case "verificar":
		m = m.startBusy("verificando")
		return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(m.verifyCmd(), m.spin.Tick))
	case "recompilar":
		if !canRebuild(m.app.WorkDir) {
			return out(stDim.Render("  /recompilar sirve para el propio Batuta (cmd/batuta/main.go). Para otros proyectos usa /verificar."))
		}
		m = m.startBusy("compilando")
		return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(m.rebuildCmd(), m.spin.Tick))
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
		return out(m.usageText() + "\n\n" + m.historyReport())
	case "cuota":
		var b strings.Builder
		b.WriteString(quotaText(m.claudeLimits) + "\n")
		b.WriteString("  " + providerStyle("agy").Render("Gemini/agy") + stDim.Render(" (su CLI no informa de la cuota; mírala en la app de Antigravity)") + "\n")
		st, err := m.app.Store.Exhausted()
		if err == nil && len(st) > 0 {
			b.WriteString("\n  Marcadas sin cuota:\n")
			for _, s := range st {
				fmt.Fprintf(&b, "    %s %s hasta las %s\n", stErr.Render("✗"), s.Key, s.Until.Local().Format("15:04"))
			}
		}
		return out(strings.TrimRight(b.String(), "\n"))
	case "modelos":
		a := m.app
		return m, tea.Sequence(tea.Println(m.wrap(echo)), func() tea.Msg { return modelsMsg{text: modelsText(a)} })
	default:
		return out(stErr.Render("  ✗ comando desconocido: /"+name) + stDim.Render("  (escribe / para ver el menú)"))
	}
}

// transcript muestra los últimos mensajes de una conversación retomada.
func (m model) transcript() string {
	const show = 4
	var b strings.Builder
	b.WriteString(stOK.Render(fmt.Sprintf("  Conversación retomada: «%s» (%d mensajes)", truncate(m.conv.Title, 50), len(m.conv.Turns))) + "\n")
	turns := m.conv.Turns
	if len(turns) > show {
		b.WriteString(stDim.Render(fmt.Sprintf("  … %d mensajes anteriores", len(turns)-show)) + "\n")
		turns = turns[len(turns)-show:]
	}
	for _, t := range turns {
		if t.Role == "user" {
			b.WriteString("\n" + stUser.Render("› ") + t.Text + "\n")
		} else {
			b.WriteString(stDim.Render("● ") + providerStyle(t.Target).Render(t.Target) + "\n" + m.markdown(t.Text) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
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
	calls := "llamadas"
	if m.calls == 1 {
		calls = "llamada"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  %s en %d %s\n", stBold.Render(thousands(m.sessionTokens)+" tokens"), m.calls, calls)
	for _, k := range keys {
		fmt.Fprintf(&b, "    %s %s\n", providerStyle(k).Render(pad(k, 32)), thousands(m.byTarget[k]))
	}
	return strings.TrimRight(b.String(), "\n")
}

// historyReport: uso de hoy y de los últimos 7 días (de usage.jsonl).
func (m model) historyReport() string {
	if m.app.Store == nil {
		return ""
	}
	now := time.Now()
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -6)
	es, err := m.app.Store.Entries(since)
	if err != nil {
		return stErr.Render("  ✗ " + err.Error())
	}
	style := func(kind, s string) string {
		switch kind {
		case "bold":
			return stBold.Render(s)
		case "dim":
			return stDim.Render(s)
		case "ok":
			return stOK.Render(s)
		case "claude", "agy":
			return providerStyle(kind).Render(s)
		}
		return s
	}
	r := usage.Report(usage.Summarize(es, since), "Últimos 7 días", style)
	return "  " + strings.ReplaceAll(r, "\n", "\n  ")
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
			fmt.Fprintf(&b, "    %s %s%s\n", pad(id, 32), stDim.Render(mo.Name), note)
		}
	}
	b.WriteString(stDim.Render("  Escribe /usar o @ para elegir una con el menú."))
	return b.String()
}

// --- vista (zona fija de abajo) ---

func (m model) View() string {
	if !m.welcomed {
		return ""
	}
	w := max(20, m.width)
	var parts []string

	// 0. Plan esperando aprobación: ocupa la zona de abajo.
	if m.review != nil {
		return m.reviewView(w)
	}
	if m.confirm != nil {
		return m.confirmView(w)
	}

	// 1. Respuesta en vivo + qué está haciendo la IA
	if m.flow != nil {
		parts = append(parts, m.flowView(w))
	} else if m.busy {
		target := m.busyTarget
		if target == "" {
			target = "siguiente IA"
		}
		if m.live != "" {
			parts = append(parts, m.livePreview(w))
		}
		act := m.activity
		if act == "" {
			act = "trabajando"
		}
		parts = append(parts, " "+m.spin.View()+" "+providerStyle(target).Render(target)+
			stDim.Render(fmt.Sprintf(" %s… %s · Esc para cancelar", act, time.Since(m.started).Round(time.Second))))
	}

	// 2. Menú de / y @
	if len(m.sugs) > 0 {
		parts = append(parts, m.renderSuggestions(w))
	}

	// 3. Archivos adjuntos pendientes
	if len(m.attachments) > 0 {
		parts = append(parts, " "+stAttach.Render("📎 "+attachmentNames(m.attachments))+
			stDim.Render("  · se envían con tu próximo mensaje · /quitar"))
	}

	// 4. Barra de estado: modo y conversación a la izquierda, IA a la derecha.
	mode := stBadgeAuto.Render("AUTO")
	if m.forced != nil {
		mode = stBadgeManual.Render("MANUAL")
	}
	leftInfo := " " + mode + " " + m.editBadge() + stDim.Render(fmt.Sprintf("  %s · %s tokens", m.convLabel(), thousands(m.sessionTokens)))
	if q := m.quotaBadge(); q != "" {
		leftInfo += stDim.Render(" · ") + q
	}
	right := ""
	switch {
	case m.forced != nil:
		right = providerStyle(m.forced.String()).Render("● " + m.forced.String())
	case m.lastTarget != "":
		right = stDim.Render("última: ") + providerStyle(m.lastTarget).Render("● "+m.lastTarget)
	default:
		right = stDim.Render("♪ batuta elige la IA")
	}
	gap := w - lipgloss.Width(leftInfo) - lipgloss.Width(right) - 1
	if gap < 1 {
		gap = 1
	}
	parts = append(parts, leftInfo+strings.Repeat(" ", gap)+right)

	// 5. Caja de texto, abajo del todo.
	box := stInput
	if m.busy {
		box = stInputB
	}
	prompt := stUser.Render("›") + " "
	parts = append(parts, box.Width(w-2).Render(lipgloss.JoinHorizontal(lipgloss.Top, prompt, m.input.View())))
	return strings.Join(parts, "\n")
}

// livePreview enseña las últimas líneas de la respuesta mientras llega.
// Al terminar se imprime completa y bien formateada en el historial.
func (m model) livePreview(w int) string { return previewBox(m.live, w) }

// previewBox: últimas líneas de un texto que está llegando.
func previewBox(live string, w int) string {
	const maxLines = 12
	wrapped := lipgloss.NewStyle().Width(max(20, w-4)).Render(strings.TrimRight(live, "\n"))
	lines := strings.Split(wrapped, "\n")
	if len(lines) > maxLines {
		lines = append([]string{stDim.Render("…")}, lines[len(lines)-maxLines:]...)
	}
	return stLive.Render(strings.Join(lines, "\n"))
}

// quotaBadge: "Claude 5 h 14 % · semana 29 %" con colores según lo gastado.
func (m model) quotaBadge() string {
	l := m.claudeLimits
	if l == nil || len(l.Windows) == 0 {
		return ""
	}
	parts := []string{providerStyle("claude").Render("Claude")}
	for _, w := range l.Windows {
		if time.Now().After(w.ResetsAt) {
			continue // ya se renovó: el dato es viejo
		}
		pct := int(w.Utilization*100 + 0.5)
		st := stOK
		switch {
		case pct >= 90:
			st = stErr
		case pct >= 70:
			st = stWarn
		}
		parts = append(parts, stDim.Render(usage.WindowLabel(w.Name)+" ")+st.Render(fmt.Sprintf("%d %%", pct)))
	}
	if len(parts) == 1 {
		return ""
	}
	return strings.Join(parts, stDim.Render(" "))
}

// quotaText: detalle de la cuota para /cuota y la bienvenida.
func quotaText(l *provider.Limits) string {
	if l == nil || len(l.Windows) == 0 {
		return stDim.Render("  Claude: aún no se sabe (se conoce tras la primera llamada a Claude)")
	}
	var b strings.Builder
	b.WriteString("  " + providerStyle("claude").Render("Claude") + stDim.Render(" (tu suscripción)") + "\n")
	for _, w := range l.Windows {
		pct := int(w.Utilization*100 + 0.5)
		reset := usage.ResetLabel(w.ResetsAt, time.Now())
		if time.Now().After(w.ResetsAt) {
			fmt.Fprintf(&b, "    %s %s\n", pad(usage.WindowLabel(w.Name), 7), stDim.Render("renovado (dato antiguo)"))
			continue
		}
		fmt.Fprintf(&b, "    %s %s %s\n", pad(usage.WindowLabel(w.Name), 7), bar(w.Utilization, 20), stDim.Render(fmt.Sprintf("%d %% · se renueva %s", pct, reset)))
	}
	if l.OverageEnabled {
		b.WriteString(stWarn.Render("    ⚠ tu cuenta permite «uso extra» de pago: Batuta para al llegar al límite, pero conviene desactivarlo") + "\n")
	}
	b.WriteString(stDim.Render("    (Batuta deja de usar Claude al llegar al límite configurado en parar_al)"))
	return b.String()
}

// bar: ▰▰▰▱▱▱ según la utilización.
func bar(u float64, n int) string {
	full := int(u*float64(n) + 0.5)
	full = min(max(full, 0), n)
	st := stOK
	switch {
	case u >= 0.9:
		st = stErr
	case u >= 0.7:
		st = stWarn
	}
	return st.Render(strings.Repeat("▰", full)) + stDim.Render(strings.Repeat("▱", n-full))
}

func (m model) convLabel() string {
	n := len(m.conv.Turns) / 2
	switch n {
	case 0:
		return "conversación nueva"
	case 1:
		return "1 intercambio"
	default:
		return fmt.Sprintf("%d intercambios", n)
	}
}

func (m model) renderSuggestions(w int) string {
	start := 0
	if m.sugIdx >= maxSuggestions {
		start = m.sugIdx - maxSuggestions + 1
	}
	end := min(len(m.sugs), start+maxSuggestions)
	labelW := 0
	for _, s := range m.sugs[start:end] {
		labelW = max(labelW, lipgloss.Width(s.label))
	}
	labelW = min(labelW, 40)
	var rows []string
	for i := start; i < end; i++ {
		s := m.sugs[i]
		label := pad(truncate(s.label, labelW), labelW)
		desc := truncate(s.desc, max(10, w-labelW-10))
		if i == m.sugIdx {
			rows = append(rows, stSugSel.Render("▸ "+label)+"  "+stDim.Render(desc))
		} else {
			rows = append(rows, "  "+stSug.Render(label)+"  "+stDim.Render(desc))
		}
	}
	if len(m.sugs) > end-start {
		rows = append(rows, stDim.Render(fmt.Sprintf("  … %d más · sigue escribiendo para filtrar", len(m.sugs)-(end-start))))
	}
	return stMenu.Width(w - 2).Render(strings.Join(rows, "\n"))
}

// --- utilidades ---

// renderDecision muestra la decisión del router de forma compacta.
func renderDecision(d router.Decision) string {
	if d.Forced {
		return stDim.Render("  ↳ ") + providerStyle(d.Chain[0].String()).Render(d.Chain[0].String()) + stDim.Render(" · elegida por ti")
	}
	why := router.KindLabel[d.Kind]
	if len(d.Keywords) > 0 {
		why += " · por «" + strings.Join(d.Keywords, "», «") + "»"
	}
	if d.Rule == "seguir conversación" {
		why = "sigue la conversación con la misma IA"
	}
	line := stDim.Render("  ↳ ") + providerStyle(d.Chain[0].String()).Render(d.Chain[0].String()) + stDim.Render(" · "+why)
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
	w := max(40, min(m.width, 110)-4)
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

// wrap ajusta un texto al ancho de la terminal para que nada se corte.
func (m model) wrap(s string) string {
	return lipgloss.NewStyle().Width(max(20, m.width-1)).Render(s)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:max(1, n-1)]) + "…"
}

// attachmentNames: "enunciado.pdf, apuntes.md".
func attachmentNames(paths []string) string {
	names := make([]string, len(paths))
	for i, p := range paths {
		names[i] = filepath.Base(p)
	}
	return strings.Join(names, ", ")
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

func flowNames(flows []orchestrator.Flow) string {
	var ns []string
	for _, f := range flows {
		ns = append(ns, f.Name)
	}
	return strings.Join(ns, ", ")
}

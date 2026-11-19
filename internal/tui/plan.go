package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Miguelas00/FusionIA/internal/app"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/orchestrator"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

// --- mensajes del orquestador ---

type planReadyMsg struct {
	plan   *orchestrator.Plan
	tokens int
	err    error
}

type stepStartMsg struct{ i int }

type stepDoneMsg struct {
	i int
	r orchestrator.StepResult
}

type flowDoneMsg struct {
	run *orchestrator.Run
	err error
}

// stepState es el estado de un paso durante la ejecución.
type stepState struct {
	status   string // "pendiente", "en curso", "hecho", "error"
	target   string
	tokens   int
	dur      time.Duration
	started  time.Time
	activity string
	live     string
}

// flowRun es un plan en ejecución (varios pasos pueden ir a la vez).
type flowRun struct {
	plan     *orchestrator.Plan
	states   []stepState
	lastLive int // paso que escribió lo último (para la vista previa)
}

func (fr *flowRun) onStream(msg streamMsg) {
	st := &fr.states[msg.step-1]
	if msg.target != st.target { // fallback a otra IA: empezar de cero
		st.target, st.live = msg.target, ""
	}
	if msg.text != "" {
		st.live += msg.text
		st.activity = "escribiendo"
		fr.lastLive = msg.step - 1
	}
	if msg.activity != "" {
		st.activity = msg.activity
	}
}

// --- crear planes ---

// startFlow crea un plan a partir de un flujo y abre la pantalla de aprobación.
func (m model) startFlow(name, goal string) (tea.Model, tea.Cmd) {
	echo := "\n" + stDim.Render("› /flujo "+name+" ") + goal
	f, ok := orchestrator.FindFlow(m.flows, name)
	if !ok {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ no existe el flujo «"+name+"» (escribe /flujo y elige del menú)")))
	}
	if goal == "" {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ falta la petición: /flujo "+name+" <qué quieres>")))
	}
	p, err := f.Plan(goal, m.attachments, m.app.WorkDir)
	if err == nil {
		err = p.Assign(m.app.Router)
	}
	if err != nil {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ "+err.Error())))
	}
	m.attachments = nil
	m.review, m.reviewIdx, m.reviewExpand = p, 0, false
	return m, tea.Println(m.wrap(echo + "\n" + stDim.Render("  Plan listo: revísalo abajo y pulsa Enter para empezar.")))
}

// startAutoPlan pide a la IA planificadora que divida la petición en pasos.
func (m model) startAutoPlan(goal string) (tea.Model, tea.Cmd) {
	echo := "\n" + stDim.Render("› /plan ") + goal
	if goal == "" {
		return m, tea.Println(m.wrap(echo + "\n" + stErr.Render("  ✗ uso: /plan <lo que quieres hacer>")))
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.busy, m.cancel, m.started = true, cancel, time.Now()
	m.live, m.activity = "", "planificando"
	if len(m.app.Cfg.Planner) > 0 {
		m.busyTarget = m.app.Cfg.Planner[0].String()
	}
	files := m.attachments
	m.attachments = nil
	a := m.app
	run := func() tea.Msg {
		p, res, err := orchestrator.AutoPlan(ctx, a, goal, files)
		tokens := 0
		if res != nil {
			tokens = res.Usage.Total()
		}
		if err == nil {
			err = p.Assign(a.Router)
		}
		return planReadyMsg{plan: p, tokens: tokens, err: err}
	}
	return m, tea.Sequence(tea.Println(m.wrap(echo)), tea.Batch(run, m.spin.Tick))
}

func (m model) handlePlanReady(msg planReadyMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.live, m.activity = false, "", "", ""
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.sessionTokens += msg.tokens
	if msg.err != nil {
		text := msg.err.Error()
		if strings.Contains(text, "context canceled") {
			text = "planificación cancelada"
		}
		return m, tea.Println(m.wrap(stErr.Render("  ✗ " + text)))
	}
	m.review, m.reviewIdx, m.reviewExpand = msg.plan, 0, false
	return m, tea.Println(m.wrap(stDim.Render(fmt.Sprintf("  Plan listo (%s tokens para planificarlo): revísalo abajo y pulsa Enter para empezar.", thousands(msg.tokens)))))
}

// --- pantalla de aprobación ---

func (m model) handleReviewKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.review
	switch k.String() {
	case "up", "k":
		m.reviewIdx = (m.reviewIdx - 1 + len(p.Steps)) % len(p.Steps)
	case "down", "j":
		m.reviewIdx = (m.reviewIdx + 1) % len(p.Steps)
	case "left", "right", "h", "l":
		dir := 1
		if k.String() == "left" || k.String() == "h" {
			dir = -1
		}
		s := p.Steps[m.reviewIdx]
		opts := m.rankedTargets()
		cur := slices.Index(opts, s.Target())
		if cur < 0 {
			cur = 0
			dir = 0
		}
		s.SetTarget(opts[(cur+dir+len(opts))%len(opts)])
	case "e", " ":
		m.reviewExpand = !m.reviewExpand
	case "n":
		p.NoCache = !p.NoCache
	case "enter":
		return m.executePlan()
	case "esc", "ctrl+c", "q":
		m.review = nil
		return m, tea.Println(stDim.Render("  Plan cancelado."))
	}
	return m, nil
}

// rankedTargets: IAs disponibles de más a menos potente.
func (m model) rankedTargets() []config.Target {
	ts := m.app.Targets()
	slices.SortStableFunc(ts, func(a, b config.Target) int {
		return modelRank(shortModel(a.Model)) - modelRank(shortModel(b.Model))
	})
	return ts
}

func (m model) reviewView(w int) string {
	p := m.review
	var rows []string
	title := stBold.Render("Plan: ") + truncate(p.Goal, max(20, w-30)) + stDim.Render("  · "+p.Source)
	rows = append(rows, title, "")
	for i, s := range p.Steps {
		marks := ""
		if s.Files && len(p.Files) > 0 {
			marks += " 📎"
		}
		if s.Edits {
			marks += stWarn.Render(" ✎ edita archivos")
		}
		if s.Light() && m.app.Cfg.LightModeOn() {
			marks += stLight.Render(" ⚡")
		}
		if len(s.Needs) > 0 {
			var nums []string
			for _, n := range s.Needs {
				nums = append(nums, fmt.Sprint(p.Index(n)+1))
			}
			marks += stDim.Render(" ← " + strings.Join(nums, ","))
		}
		marks += stDim.Render(" ~" + kTokens(m.stepEstimate(p, s)))
		label := fmt.Sprintf("%d. %s", i+1, pad(truncate(s.Title, 34), 34))
		target := providerStyle(s.Target().String()).Render(pad(s.Target().String(), 28))
		if i == m.reviewIdx {
			rows = append(rows, stSugSel.Render("▸ "+label)+"  "+stDim.Render("◂ ")+target+stDim.Render(" ▸")+marks)
			if m.reviewExpand {
				instr := lipgloss.NewStyle().Width(max(20, w-12)).Render(strings.TrimSpace(strings.ReplaceAll(s.Prompt, "{{peticion}}", p.Goal)))
				rows = append(rows, stLive.Render(stDim.Render(instr)))
			}
		} else {
			rows = append(rows, "  "+label+"    "+target+"  "+marks)
		}
	}
	if len(p.Files) > 0 {
		var names []string
		for _, f := range p.Files {
			names = append(names, filepath.Base(f))
		}
		rows = append(rows, "", stDim.Render("📎 Adjuntos: "+strings.Join(names, ", ")+" (solo los reciben los pasos marcados)"))
	}
	gasto := stDim.Render("Gasto: " + p.CostSummary())
	if c := m.claudeEstimate(p); c > 0 {
		st := stDim
		if w := m.app.Cfg.WarnAt(); w > 0 && c >= w {
			st = stWarn
		}
		gasto += stDim.Render(" · ") + st.Render("Claude ≈ "+thousands(c)+" tokens")
	}
	rows = append(rows, "", gasto+stDim.Render("  ·  ")+stLight.Render("⚡")+stDim.Render(" ligero"))
	cacheNote := stDim.Render("♻ reutiliza pasos idénticos ya hechos")
	if p.NoCache {
		cacheNote = stWarn.Render("♻ caché desactivada: se rehace todo")
	}
	if m.app.Cache == nil {
		cacheNote = ""
	}
	if cacheNote != "" {
		rows = append(rows, cacheNote)
	}
	rows = append(rows, stUser.Render("↑↓")+stDim.Render(" paso · ")+stUser.Render("←→")+stDim.Render(" cambiar IA · ")+
		stUser.Render("e")+stDim.Render(" instrucciones · ")+stUser.Render("n")+stDim.Render(" sin caché · ")+
		stUser.Render("Enter")+stDim.Render(" ejecutar · ")+stUser.Render("Esc")+stDim.Render(" cancelar"))
	return stPlan.Width(w - 2).Render(strings.Join(rows, "\n"))
}

// --- ejecución ---

func (m model) executePlan() (tea.Model, tea.Cmd) {
	p := m.review
	m.review = nil
	fr := &flowRun{plan: p, states: make([]stepState, len(p.Steps)), lastLive: -1}
	for i, s := range p.Steps {
		fr.states[i] = stepState{status: "pendiente", target: s.Target().String()}
	}
	m.flow = fr
	ctx, cancel := context.WithCancel(context.Background())
	m.busy, m.cancel, m.started = true, cancel, time.Now()
	m.live, m.activity, m.busyTarget = "", "", ""

	a, b := m.app, m.bridge
	run := func() tea.Msg {
		r, err := orchestrator.Execute(ctx, a, p, orchestrator.Hooks{
			OnStepStart: func(i int, _ *orchestrator.Step) { b.send(stepStartMsg{i: i}) },
			OnEvent: func(i int, t config.Target, e provider.Event) {
				b.send(streamMsg{target: t.String(), text: e.Text, activity: e.Activity, step: i + 1})
			},
			OnFallback: func(i int, from config.Target, err error) {
				b.send(fallbackMsg{text: fmt.Sprintf("%s %s → pruebo el siguiente", from, app.FallbackReason(from, err))})
			},
			OnStepDone: func(i int, r orchestrator.StepResult) { b.send(stepDoneMsg{i: i, r: r}) },
		})
		return flowDoneMsg{run: r, err: err}
	}
	header := "\n" + stBold.Render("▶ Ejecutando: ") + p.Goal + stDim.Render("  · "+p.CostSummary())
	return m, tea.Sequence(tea.Println(m.wrap(header)), tea.Batch(run, m.spin.Tick))
}

func (m model) handleStepStart(msg stepStartMsg) (tea.Model, tea.Cmd) {
	if m.flow == nil {
		return m, nil
	}
	st := &m.flow.states[msg.i]
	st.status, st.started, st.activity = "en curso", time.Now(), "pensando"
	return m, nil
}

func (m model) handleStepDone(msg stepDoneMsg) (tea.Model, tea.Cmd) {
	if m.flow == nil {
		return m, nil
	}
	st := &m.flow.states[msg.i]
	s := m.flow.plan.Steps[msg.i]
	n := fmt.Sprintf("%d/%d", msg.i+1, len(m.flow.plan.Steps))
	if msg.r.Err != nil {
		st.status = "error"
		return m, tea.Println(m.wrap(stErr.Render("  ✗ " + n + " " + s.Title + ": " + msg.r.Err.Error())))
	}
	res := msg.r.Res
	if res.Limits != nil && res.Target.Provider == "claude" {
		m.claudeLimits = res.Limits
	}
	st.status, st.target, st.live = "hecho", res.Target.String(), ""
	st.tokens, st.dur = res.Usage.Total(), res.Duration
	m.sessionTokens += st.tokens
	m.byTarget[st.target] += st.tokens
	m.calls++
	m.lastTarget = st.target
	info := fmt.Sprintf(" · %s tokens · %s", thousands(st.tokens), st.dur.Round(100*time.Millisecond))
	if res.Cached {
		info = " · ♻ reutilizado de la caché (0 tokens)"
	}
	line := stOK.Render("  ✓ "+n) + " " + s.Title + stDim.Render(" · ") + providerStyle(st.target).Render(st.target) +
		stDim.Render(info+" → "+relPath(m.app.WorkDir, msg.r.File))
	return m, tea.Println(m.wrap(line))
}

func (m model) handleFlowDone(msg flowDoneMsg) (tea.Model, tea.Cmd) {
	fr := m.flow
	m.flow = nil
	m.busy, m.busyTarget, m.live, m.activity = false, "", "", ""
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if fr == nil {
		return m, nil
	}
	var out strings.Builder
	var shown []string
	total := 0
	var last *orchestrator.StepResult
	if msg.run != nil {
		for i := range msg.run.Results {
			r := msg.run.Results[i]
			if r.Res == nil {
				continue
			}
			total += r.Res.Usage.Total()
			last = &msg.run.Results[i]
			if r.Step.Show {
				out.WriteString("\n" + stDim.Render("● ") + stBold.Render(r.Step.Title) + stDim.Render(" · ") +
					providerStyle(r.Res.Target.String()).Render(r.Res.Target.String()) + "\n" + m.markdown(r.Res.Text) + "\n")
				shown = append(shown, "## "+r.Step.Title+"\n\n"+r.Res.Text)
			}
		}
	}
	if msg.err != nil {
		text := msg.err.Error()
		if strings.Contains(text, "context canceled") {
			text = "ejecución cancelada"
		}
		out.WriteString(stErr.Render("  ✗ "+text) + "\n")
	} else {
		out.WriteString(stOK.Render("  ✔ Plan completado") + stDim.Render(fmt.Sprintf(" · %s tokens", thousands(total))))
	}
	if msg.run != nil {
		out.WriteString(stDim.Render(" · resultados en " + relPath(m.app.WorkDir, msg.run.Dir)))
	}
	// Memoria: el resultado del plan entra en la conversación para poder seguir
	// ("ahora hazlo más corto") con la IA del último paso.
	if last != nil && len(shown) > 0 {
		m.conv.AddExchange(fr.plan.Goal+"\n["+fr.plan.Source+"]", strings.Join(shown, "\n\n"),
			last.Res.Target.String(), last.Res.Target.Provider, last.Res.SessionID, total)
		if m.convs != nil {
			_ = m.convs.Save(m.conv)
		}
	}
	return m, tea.Println(out.String())
}

// flowView: lista de pasos con su estado mientras se ejecuta el plan.
func (m model) flowView(w int) string {
	fr := m.flow
	var rows []string
	for i, s := range fr.plan.Steps {
		st := fr.states[i]
		icon, style := "·", stDim
		switch st.status {
		case "en curso":
			icon, style = m.spin.View(), lipgloss.NewStyle()
		case "hecho":
			icon, style = stOK.Render("✓"), lipgloss.NewStyle()
		case "error":
			icon, style = stErr.Render("✗"), stErr
		}
		info := providerStyle(st.target).Render(st.target)
		switch st.status {
		case "hecho":
			info += stDim.Render(fmt.Sprintf(" · %s tokens · %s", thousands(st.tokens), st.dur.Round(time.Second)))
		case "en curso":
			act := st.activity
			if act == "" {
				act = "trabajando"
			}
			info += stDim.Render(fmt.Sprintf(" · %s… %s", act, time.Since(st.started).Round(time.Second)))
		}
		row := fmt.Sprintf("%s %s  %s", icon, style.Render(pad(fmt.Sprintf("%d. %s", i+1, truncate(s.Title, 34)), 38)), info)
		rows = append(rows, lipgloss.NewStyle().MaxWidth(max(20, w-6)).Render(row)) // recortar, no partir
	}
	panel := stPlan.Width(w - 2).Render(strings.Join(rows, "\n") + "\n" + stDim.Render("Esc para cancelar"))
	if fr.lastLive >= 0 && fr.states[fr.lastLive].status == "en curso" && fr.states[fr.lastLive].live != "" {
		title := stDim.Render(fmt.Sprintf(" %d. %s:", fr.lastLive+1, fr.plan.Steps[fr.lastLive].Title))
		return title + "\n" + previewBox(fr.states[fr.lastLive].live, w) + "\n" + panel
	}
	return panel
}

func relPath(base, p string) string {
	if r, err := filepath.Rel(base, p); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return p
}

// stepEstimate: tokens que se calcula que gastará un paso.
func (m model) stepEstimate(p *orchestrator.Plan, s *orchestrator.Step) int {
	if m.app.Store == nil {
		return 0
	}
	in := len(s.Prompt)/4 + 3000*len(s.Needs) // ~3k por cada resultado previo
	if s.Files {
		in += int(p.FileBytes / 4)
	}
	return m.app.Store.EstimateTask(s.Target(), s.Light() && m.app.Cfg.LightModeOn(), in)
}

// claudeEstimate: total estimado de los pasos que van a Claude.
func (m model) claudeEstimate(p *orchestrator.Plan) int {
	total := 0
	for _, s := range p.Steps {
		if usage.IsClaude(s.Target()) {
			total += m.stepEstimate(p, s)
		}
	}
	return total
}

// kTokens: 12345 → "12k".
func kTokens(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%dk", (n+500)/1000)
}

package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/FusionIA/internal/app"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/gitsafe"
	"github.com/Miguelas00/FusionIA/internal/verify"
)

// ErrRestart: /recompilar terminó bien y Batuta debe relanzarse con la versión nueva.
var ErrRestart = errors.New("reiniciar batuta")

const (
	verifyTimeout = 10 * time.Minute
	diffMaxLines  = 400
)

// undoEntry: una petición que editó archivos y se puede deshacer.
type undoEntry struct {
	snap  gitsafe.Snapshot
	label string
	files int
}

// fixState: autocorrección en curso (la IA arregla un fallo de verificación).
type fixState struct {
	attempt int
	snap    *gitsafe.Snapshot // foto de ANTES de la petición original: /deshacer lo deshace todo
	target  config.Target
}

// editReportMsg: lo que cambió una edición y si el proyecto sigue funcionando.
type editReportMsg struct {
	snap    gitsafe.Snapshot
	changes []gitsafe.Change
	checked bool
	vres    verify.Result
	err     error
}

type verifyOnlyMsg struct {
	res  verify.Result
	none bool
}
type undoDoneMsg struct {
	files []string
	label string
	err   error
}
type diffMsg struct {
	text, tree string
	err        error
}
type rebuildMsg struct {
	res verify.Result
}

// editLabel es la insignia de la barra de estado.
func (m model) editBadge() string {
	switch {
	case m.edit && m.inRepo:
		return stBadgeEdit.Render("✏ EDITAR")
	case m.edit:
		return stBadgeEditRisk.Render("✏ EDITAR sin git")
	}
	return stDim.Render("solo lectura")
}

// checksFor: comandos de verificación (config o detectados).
func (m model) checksFor() []verify.Check {
	if len(m.app.Cfg.Verify) > 0 {
		return verify.Parse(m.app.Cfg.Verify)
	}
	return verify.Detect(m.app.WorkDir)
}

// checkEdits mira qué cambió la IA y verifica el proyecto (en segundo plano).
func (m model) checkEdits(snap *gitsafe.Snapshot, printed tea.Cmd) (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	m.busy, m.cancel, m.started = true, cancel, time.Now()
	m.busyTarget, m.live, m.activity = "verificación", "", "comprobando cambios"
	checks, dir := m.checksFor(), m.app.WorkDir
	s := *snap
	work := func() tea.Msg {
		cs, err := s.Changes()
		rep := editReportMsg{snap: s, changes: cs, err: err}
		if err == nil && len(cs) > 0 && len(checks) > 0 {
			rep.checked = true
			rep.vres = verify.Run(ctx, dir, checks, verifyTimeout)
		}
		return rep
	}
	return m, tea.Sequence(printed, tea.Batch(work, m.spin.Tick))
}

func (m model) handleEditReport(r editReportMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if r.err != nil {
		m.fix = nil
		return m, tea.Println(m.wrap(stWarn.Render("  ⚠ no pude comprobar los cambios: " + r.err.Error())))
	}
	if len(r.changes) == 0 {
		m.fix = nil
		return m, nil // solo respondió: nada que enseñar
	}
	var b strings.Builder
	added, deleted := gitsafe.Totals(r.changes)
	fmt.Fprintf(&b, "  %s %d archivo%s %s\n", stBold.Render("✏ Cambios:"), len(r.changes), plural(len(r.changes)),
		stOK.Render(fmt.Sprintf("+%d", added))+" "+stErr.Render(fmt.Sprintf("−%d", deleted)))
	for i, c := range r.changes {
		if i == 8 {
			fmt.Fprintf(&b, "    %s\n", stDim.Render(fmt.Sprintf("… y %d más", len(r.changes)-8)))
			break
		}
		fmt.Fprintf(&b, "    %s %s %s\n", statusMark(c.Status), c.Path, stDim.Render(fmt.Sprintf("+%d −%d", c.Added, c.Deleted)))
	}
	if n := len(m.undo); n == 0 || m.undo[n-1].snap.Tree != r.snap.Tree {
		m.undo = append(m.undo, undoEntry{snap: r.snap, files: len(r.changes), label: m.lastPrompt})
	}

	next := tea.Cmd(nil)
	switch {
	case !r.checked:
		b.WriteString("  " + stDim.Render("(sin verificar: no sé cómo compilar/probar este proyecto; define `verificar:` en .batuta/config.yaml)") + "\n")
		m.fix = nil
	case r.vres.OK:
		fmt.Fprintf(&b, "  %s %s\n", stOK.Render("✓ Verificado"), stDim.Render(fmt.Sprintf("(%s · %s)", r.vres.Label, r.vres.Duration.Round(100*time.Millisecond))))
		m.fix = nil
	default:
		fmt.Fprintf(&b, "  %s %s\n", stErr.Render("✗ Falla"), stDim.Render("`"+r.vres.Label+"`"))
		b.WriteString(indent(truncate(lastLines(r.vres.Output, 12), 1500), "    ") + "\n")
		attempt, tries := 1, m.app.Cfg.AutoFixTries()
		if m.fix != nil {
			attempt = m.fix.attempt + 1
		}
		if attempt <= tries && m.lastTarget != "" {
			m, next = m.startFix(r, attempt, tries, &b)
		} else {
			m.fix = nil
			if tries > 0 {
				b.WriteString("  " + stWarn.Render("↻ Sin más intentos automáticos.") + stDim.Render(" Pídele a otra IA que lo mire: @claude:sonnet arregla el fallo") + "\n")
			}
		}
	}
	b.WriteString("  " + stDim.Render("/diff para ver el detalle · /deshacer para volver atrás"))
	if next != nil {
		return m, tea.Sequence(tea.Println(m.wrap(b.String())), next)
	}
	return m, tea.Println(m.wrap(b.String()))
}

// startFix prepara y lanza un intento de autocorrección. Devuelve el comando de lanzamiento.
func (m model) startFix(r editReportMsg, attempt, tries int, b *strings.Builder) (model, tea.Cmd) {
	target, err := config.ParseTarget(m.lastTarget)
	if err != nil {
		m.fix = nil
		return m, nil
	}
	note := ""
	// Último intento y la IA era Gemini: subir a Sonnet (una sola llamada) si hay cuota.
	if attempt == tries && tries >= 2 && target.Provider == "agy" && m.app.Router.Installed["claude"] {
		esc := config.Target{Provider: "claude", Model: "sonnet"}
		out := false
		if m.app.Store != nil {
			_, out = m.app.Store.ExhaustedUntil(esc)
		}
		if !out && !m.app.Cfg.IsDisabled(esc) {
			target, note = esc, " (subo a Sonnet: el último intento)"
		}
	}
	task, err := app.Prepare(verify.FixPrompt(r.vres, attempt, tries), nil, &target)
	if err != nil {
		m.fix = nil
		return m, nil
	}
	task.AllowEdits = true
	d, err := m.app.Decide(task)
	if err != nil {
		m.fix = nil
		return m, nil
	}
	snap := r.snap
	if m.fix != nil && m.fix.snap != nil {
		snap = *m.fix.snap
	}
	m.fix = &fixState{attempt: attempt, snap: &snap, target: target}
	fmt.Fprintf(b, "  %s\n", stWarn.Render(fmt.Sprintf("↻ Autocorrección %d/%d con %s%s", attempt, tries, target, note)))
	mm, cmd := m.launch(task, d, "")
	return mm.(model), cmd
}

// --- comandos ---

func (m model) editStateText() string {
	switch {
	case m.edit && m.inRepo:
		return stOK.Render("  ✏ Modo editar ACTIVADO") + stDim.Render(": la IA puede modificar archivos. Antes de cada edición guardo una foto del proyecto: /diff para ver cambios, /deshacer para volver atrás.")
	case m.edit:
		return stWarn.Render("  ✏ Modo editar ACTIVADO sin git") + stDim.Render(": esta carpeta no es un repositorio, así que NO podré deshacer. Haz `git init` si quieres red de seguridad.")
	}
	return stDim.Render("  Modo editar desactivado: la IA solo lee y propone. /editar para activarlo.")
}

func (m model) undoCmd() tea.Cmd {
	n := len(m.undo)
	e := m.undo[n-1]
	return func() tea.Msg {
		files, err := e.snap.Restore()
		return undoDoneMsg{files: files, label: e.label, err: err}
	}
}

func (m model) diffCmd() tea.Cmd {
	e := m.undo[len(m.undo)-1]
	return func() tea.Msg {
		d, err := e.snap.Diff()
		return diffMsg{text: d, tree: e.snap.Tree, err: err}
	}
}

func (m model) verifyCmd() tea.Cmd {
	checks, dir := m.checksFor(), m.app.WorkDir
	ctx, cancel := context.WithCancel(context.Background())
	_ = cancel
	return func() tea.Msg {
		if len(checks) == 0 {
			return verifyOnlyMsg{none: true}
		}
		return verifyOnlyMsg{res: verify.Run(ctx, dir, checks, verifyTimeout)}
	}
}

func (m model) rebuildCmd() tea.Cmd {
	dir := m.app.WorkDir
	return func() tea.Msg {
		c := verify.Check{Label: "go build -o bin/batuta ./cmd/batuta", Cmd: []string{"go", "build", "-o", "bin/batuta", "./cmd/batuta"}}
		return rebuildMsg{res: verify.Run(context.Background(), dir, []verify.Check{c}, verifyTimeout)}
	}
}

func canRebuild(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "cmd", "batuta", "main.go"))
	return err == nil
}

// startBusy marca la TUI como ocupada con una tarea que no es de una IA.
func (m model) startBusy(what string) model {
	m.busy, m.started = true, time.Now()
	m.busyTarget, m.live, m.activity = what, "", what
	return m
}

func (m model) handleUndoDone(r undoDoneMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ no pude deshacer: " + r.err.Error())))
	}
	m.undo = m.undo[:len(m.undo)-1]
	var b strings.Builder
	fmt.Fprintf(&b, "  %s %d archivo%s restaurado%s", stOK.Render("↶ Deshecho:"), len(r.files), plural(len(r.files)), plural(len(r.files)))
	if r.label != "" {
		b.WriteString(stDim.Render("  («" + truncate(r.label, 60) + "»)"))
	}
	for i, f := range r.files {
		if i == 8 {
			b.WriteString("\n    " + stDim.Render(fmt.Sprintf("… y %d más", len(r.files)-8)))
			break
		}
		b.WriteString("\n    " + f)
	}
	if len(m.undo) > 0 {
		b.WriteString("\n  " + stDim.Render(fmt.Sprintf("Quedan %d cambio%s más que se pueden deshacer.", len(m.undo), plural(len(m.undo)))))
	}
	return m, tea.Println(m.wrap(b.String()))
}

func (m model) handleDiff(r diffMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	if r.err != nil {
		return m, tea.Println(m.wrap(stErr.Render("  ✗ " + r.err.Error())))
	}
	if strings.TrimSpace(r.text) == "" {
		return m, tea.Println(m.wrap(stDim.Render("  Sin cambios desde la última edición.")))
	}
	lines := strings.Split(strings.TrimRight(r.text, "\n"), "\n")
	var b strings.Builder
	for i, l := range lines {
		if i == diffMaxLines {
			fmt.Fprintf(&b, "%s\n", stDim.Render(fmt.Sprintf("… %d líneas más. Complétalo con: git diff %s", len(lines)-diffMaxLines, r.tree[:min(10, len(r.tree))])))
			break
		}
		switch {
		case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "diff "), strings.HasPrefix(l, "index "):
			b.WriteString(stBold.Render(l))
		case strings.HasPrefix(l, "@@"):
			b.WriteString(stUser.Render(l))
		case strings.HasPrefix(l, "+"):
			b.WriteString(stOK.Render(l))
		case strings.HasPrefix(l, "-"):
			b.WriteString(stErr.Render(l))
		default:
			b.WriteString(stDim.Render(l))
		}
		b.WriteString("\n")
	}
	return m, tea.Println(strings.TrimRight(b.String(), "\n"))
}

func (m model) handleVerifyOnly(r verifyOnlyMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	switch {
	case r.none:
		return m, tea.Println(m.wrap(stWarn.Render("  No sé cómo verificar este proyecto.") + stDim.Render(" Pon en .batuta/config.yaml:  verificar: [\"make\", \"make test\"]")))
	case r.res.OK:
		return m, tea.Println(m.wrap(fmt.Sprintf("  %s %s", stOK.Render("✓ Todo bien"), stDim.Render(fmt.Sprintf("(%d comando%s · %s)", r.res.Ran, plural(r.res.Ran), r.res.Duration.Round(100*time.Millisecond))))))
	}
	return m, tea.Println(m.wrap(fmt.Sprintf("  %s %s\n%s", stErr.Render("✗ Falla"), stDim.Render("`"+r.res.Label+"`"), indent(lastLines(r.res.Output, 25), "    "))))
}

func (m model) handleRebuild(r rebuildMsg) (tea.Model, tea.Cmd) {
	m.busy, m.busyTarget, m.activity = false, "", ""
	if !r.res.OK {
		return m, tea.Println(m.wrap(fmt.Sprintf("  %s\n%s", stErr.Render("✗ No compila"), indent(lastLines(r.res.Output, 25), "    "))))
	}
	m.restart = true
	return m, tea.Sequence(tea.Println(m.wrap(stOK.Render("  ✓ Compilado. Reiniciando Batuta con la versión nueva…"))), tea.Quit)
}

// --- utilidades de texto ---

func statusMark(s byte) string {
	switch s {
	case 'A':
		return stOK.Render("+")
	case 'D':
		return stErr.Render("−")
	}
	return stWarn.Render("~")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func indent(s, pre string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = pre + stDim.Render(l)
	}
	return strings.Join(lines, "\n")
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = append([]string{"…"}, lines[len(lines)-n:]...)
	}
	return strings.Join(lines, "\n")
}

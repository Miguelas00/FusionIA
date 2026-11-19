package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/FusionIA/internal/app"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

func testApp(t *testing.T) *app.App {
	t.Helper()
	cfg, err := config.Parse(config.DefaultsYAML())
	if err != nil {
		t.Fatal(err)
	}
	inst := map[string]bool{"claude": true, "agy": true}
	return &app.App{Cfg: cfg, Router: &router.Router{Cfg: cfg, Installed: inst}, WorkDir: t.TempDir()}
}

func TestParseCommand(t *testing.T) {
	cases := []struct {
		in, name, arg string
		ok            bool
	}{
		{"/usar claude:opus", "usar", "claude:opus", true},
		{"  /AYUDA ", "ayuda", "", true},
		{"/ruta Haz la memoria", "ruta", "Haz la memoria", true},
		{"hola /usar", "", "", false},
		{"/", "", "", false},
	}
	for _, c := range cases {
		n, a, ok := parseCommand(c.in)
		if n != c.name || a != c.arg || ok != c.ok {
			t.Errorf("parseCommand(%q) = %q,%q,%v", c.in, n, a, ok)
		}
	}
	if canonical("model") != "usar" || canonical("quit") != "salir" || canonical("nada") != "" {
		t.Error("alias mal resueltos")
	}
}

func TestParseForced(t *testing.T) {
	inst := map[string]bool{"claude": true, "agy": false}
	if tg, err := parseForced("claude:opus", inst, nil); err != nil || tg.String() != "claude:opus" {
		t.Errorf("claude:opus debería valer: %v %v", tg, err)
	}
	if _, err := parseForced("agy:x", inst, nil); err == nil {
		t.Error("agy no disponible: debería fallar")
	}
	if _, err := parseForced("openai", inst, nil); err == nil {
		t.Error("proveedor desconocido: debería fallar")
	}
	if _, err := parseForced("claude:opus", inst, []string{"claude:opus"}); err == nil {
		t.Error("desactivado: debería fallar")
	}
}

func press(m model, text string) model {
	m.setInput(text) // como si se hubiera escrito: recalcula el menú
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return next.(model)
}

func TestManualAndAutoMode(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.welcomed = true
	m = press(m, "/usar agy:gemini-3.8-flash-low")
	if m.forced == nil || m.forced.String() != "agy:gemini-3.8-flash-low" {
		t.Fatalf("/usar no fijó el destino: %v", m.forced)
	}
	if !strings.Contains(m.View(), "MANUAL") {
		t.Error("la barra inferior debería mostrar el modo manual")
	}
	m = press(m, "/usar agy:claude-opus-4-6-thinking") // desactivado por defecto
	if m.forced.String() != "agy:gemini-3.8-flash-low" {
		t.Error("un destino desactivado no debe sustituir al actual")
	}
	m = press(m, "/auto")
	if m.forced != nil {
		t.Fatal("/auto debería volver al modo automático")
	}
	if len(m.history) != 3 || m.input.Value() != "" {
		t.Errorf("historial/caja inesperados: %v %q", m.history, m.input.Value())
	}
}

func TestEnterWhileBusyKeepsText(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.busy = true
	m = press(m, "otra pregunta")
	if m.input.Value() != "otra pregunta" {
		t.Error("si una IA está trabajando, el texto no debe perderse")
	}
}

func TestThousands(t *testing.T) {
	for in, want := range map[int]string{0: "0", 999: "999", 1000: "1.000", 1234567: "1.234.567"} {
		if got := thousands(in); got != want {
			t.Errorf("thousands(%d) = %q", in, got)
		}
	}
}

func typeText(m model, s string) model {
	for _, r := range s {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(model)
	}
	return m
}

func TestSlashMenu(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.welcomed = true
	m = typeText(m, "/")
	if len(m.sugs) != len(commands) {
		t.Fatalf("con '/' deberían salir todos los comandos: %d", len(m.sugs))
	}
	m = typeText(m, "us")
	if len(m.sugs) == 0 || m.sugs[0].label != "/usar <ia>" {
		t.Fatalf("'/us' debería sugerir /usar: %+v", m.sugs)
	}
	if !strings.Contains(m.View(), "/usar") {
		t.Error("el menú debería verse en pantalla")
	}
	// Enter en un comando con argumentos: completa y abre el menú de IAs.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if m.input.Value() != "/usar " || len(m.sugs) == 0 || !strings.Contains(m.sugs[0].label, ":") {
		t.Fatalf("debería completar '/usar ' y listar IAs: %q %+v", m.input.Value(), m.sugs)
	}
	for _, s := range m.sugs {
		if strings.Contains(s.label, "claude-opus-4-6") {
			t.Error("no debe ofrecer modelos desactivados")
		}
	}
	// Elegir la segunda con ↓ y Enter: queda en modo manual.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(model)
	want := m.sugs[1].label
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if m.forced == nil || m.forced.String() != want {
		t.Fatalf("debería quedar fijada %s: %v", want, m.forced)
	}
}

func TestAtMenuCompletes(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m = typeText(m, "@flash-l")
	if len(m.sugs) != 1 || m.sugs[0].label != "agy:gemini-3.8-flash-low" {
		t.Fatalf("'@flash-l' debería sugerir flash-low: %+v", m.sugs)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(model)
	if m.input.Value() != "@agy:gemini-3.8-flash-low " || len(m.sugs) != 0 {
		t.Fatalf("Tab debería completar y cerrar el menú: %q", m.input.Value())
	}
}

func TestLivePreview(t *testing.T) {
	m := newModel(testApp(t), "dark", nil, nil)
	m.welcomed, m.busy, m.busyTarget = true, true, "agy:gemini-3.8-flash-low"
	next, _ := m.Update(streamMsg{target: "agy:gemini-3.8-flash-low", text: "Hola, "})
	next, _ = next.(model).Update(streamMsg{target: "agy:gemini-3.8-flash-low", text: "esto llega en vivo"})
	m = next.(model)
	if v := m.View(); !strings.Contains(v, "esto llega en vivo") || !strings.Contains(v, "escribiendo") {
		t.Fatalf("la respuesta en vivo debería verse:\n%s", v)
	}
	// Si cambia de IA (fallback), lo anterior se descarta.
	next, _ = m.Update(streamMsg{target: "claude:sonnet", text: "otra"})
	if m = next.(model); m.live != "otra" {
		t.Fatalf("al cambiar de IA debería empezar de cero: %q", m.live)
	}
}

func TestAttachFlow(t *testing.T) {
	a := testApp(t)
	os.MkdirAll(filepath.Join(a.WorkDir, "docs"), 0o755)
	os.WriteFile(filepath.Join(a.WorkDir, "docs", "enunciado.md"), []byte("# Práctica 2"), 0o644)
	os.WriteFile(filepath.Join(a.WorkDir, ".oculto"), []byte("x"), 0o644)
	m := newModel(a, "dark", nil, nil)
	m.welcomed = true

	m = typeText(m, "/adjuntar ")
	if len(m.sugs) != 1 || m.sugs[0].label != "docs/" {
		t.Fatalf("debería listar la carpeta (sin ocultos): %+v", m.sugs)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // entrar en docs/
	m = next.(model)
	if m.input.Value() != "/adjuntar docs/" || len(m.sugs) != 1 || m.sugs[0].label != "enunciado.md" {
		t.Fatalf("Enter en una carpeta debería abrirla: %q %+v", m.input.Value(), m.sugs)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // adjuntar
	m = next.(model)
	if len(m.attachments) != 1 || filepath.Base(m.attachments[0]) != "enunciado.md" {
		t.Fatalf("debería quedar adjuntado: %v", m.attachments)
	}
	if !strings.Contains(m.View(), "📎 enunciado.md") {
		t.Error("el adjunto debería verse encima de la caja")
	}
	m = press(m, "/quitar")
	if len(m.attachments) != 0 {
		t.Fatal("/quitar debería vaciar los adjuntos")
	}
	m = press(m, "/adjuntar no-existe.pdf")
	if len(m.attachments) != 0 {
		t.Fatal("no debe adjuntar archivos que no existen")
	}
}

func TestFlowReviewScreen(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := newModel(testApp(t), "dark", nil, nil)
	m.welcomed = true
	m = typeText(m, "/flujo me")
	if len(m.sugs) != 1 || m.sugs[0].label != "memoria" {
		t.Fatalf("'/flujo me' debería sugerir memoria: %+v", m.sugs)
	}
	m = press(m, "/flujo memoria Haz la memoria de la práctica 2 de Redes")
	if m.review == nil || len(m.review.Steps) != 3 {
		t.Fatalf("debería abrirse el plan con 3 pasos: %+v", m.review)
	}
	v := m.View()
	for _, want := range []string{"Plan:", "Leer el enunciado", "claude:opus", "Gasto:", "Enter"} {
		if !strings.Contains(v, want) {
			t.Errorf("la pantalla del plan debería mostrar %q:\n%s", want, v)
		}
	}
	// Bajar al paso 2 (Opus) y cambiar la IA con →
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	next, _ = next.(model).Update(tea.KeyMsg{Type: tea.KeyRight})
	m = next.(model)
	if got := m.review.Steps[1].Target().String(); got != "claude:sonnet" {
		t.Fatalf("→ debería pasar de opus a sonnet, no a %s", got)
	}
	if !strings.Contains(m.review.CostSummary(), "sonnet") {
		t.Error("el gasto debería actualizarse")
	}
	// Esc cancela sin ejecutar nada.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m = next.(model); m.review != nil || m.busy {
		t.Fatal("Esc debería cancelar el plan")
	}
}

func TestParallelStepsInFlowView(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := newModel(testApp(t), "dark", nil, nil)
	m.welcomed = true
	m.width = 140
	m = press(m, "/flujo investigar La historia de internet")
	p := m.review
	m.review = nil
	m.flow = &flowRun{plan: p, states: make([]stepState, len(p.Steps)), lastLive: -1}
	m.busy = true
	for i := range p.Steps {
		next, _ := m.Update(stepStartMsg{i: i})
		m = next.(model)
	}
	next, _ := m.Update(streamMsg{step: 1, target: p.Steps[0].Target().String(), text: "notas del paso uno"})
	next, _ = next.(model).Update(streamMsg{step: 2, target: p.Steps[1].Target().String(), activity: "buscando en internet"})
	m = next.(model)
	v := m.View()
	if !strings.Contains(v, "notas del paso uno") || !strings.Contains(v, "buscando en internet") || strings.Count(v, "escribiendo") != 1 {
		t.Fatalf("cada paso debería mostrar su propio estado:\n%s", v)
	}
}

func TestExpensiveClaudeTaskAsksFirst(t *testing.T) {
	a := testApp(t)
	st, _ := usage.Open(t.TempDir())
	a.Store = st
	big := filepath.Join(a.WorkDir, "apuntes.md")
	os.WriteFile(big, []byte(strings.Repeat("apuntes ", 60000)), 0o644) // ~120k tokens
	m := newModel(a, "dark", nil, nil)
	m.welcomed = true
	m.attachments = []string{big}
	m = press(m, "Redacta la memoria de la práctica 2")
	if m.confirm == nil || m.busy {
		t.Fatal("una memoria con ~120k tokens para Opus debería pedir confirmación antes")
	}
	if v := m.View(); !strings.Contains(v, "Tarea cara") || !strings.Contains(v, "claude:opus") {
		t.Fatalf("debería explicar el gasto:\n%s", v)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	m = next.(model)
	if m.confirm != nil || !m.busy || !strings.HasPrefix(m.busyTarget, "agy:") {
		t.Fatalf("g debería lanzarla con Gemini: %q busy=%v", m.busyTarget, m.busy)
	}

	// Esc: no se lanza nada
	m2 := newModel(a, "dark", nil, nil)
	m2.welcomed = true
	m2.attachments = []string{big}
	m2 = press(m2, "Redacta la memoria de la práctica 2")
	next, _ = m2.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m2 = next.(model); m2.confirm != nil || m2.busy {
		t.Fatal("Esc debería cancelar sin gastar")
	}
}

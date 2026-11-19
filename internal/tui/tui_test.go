package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Miguelas00/FusionIA/internal/app"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/router"
)

func testApp(t *testing.T) *app.App {
	t.Helper()
	cfg, err := config.Parse(config.DefaultsYAML())
	if err != nil {
		t.Fatal(err)
	}
	inst := map[string]bool{"claude": true, "agy": true}
	return &app.App{Cfg: cfg, Router: &router.Router{Cfg: cfg, Installed: inst}}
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
	m.input.SetValue(text)
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return next.(model)
}

func TestManualAndAutoMode(t *testing.T) {
	m := newModel(testApp(t), "dark", nil)
	m = press(m, "/usar agy:gemini-3.8-flash-low")
	if m.forced == nil || m.forced.String() != "agy:gemini-3.8-flash-low" {
		t.Fatalf("/usar no fijó el destino: %v", m.forced)
	}
	if !strings.Contains(m.View(), "manual") {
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
	m := newModel(testApp(t), "dark", nil)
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

package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultsValid(t *testing.T) {
	c, err := Parse(DefaultsYAML())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate([]string{"claude", "agy"}); err != nil {
		t.Fatal(err)
	}
	if len(c.Default) == 0 || len(c.Rules) == 0 || c.QuotaCooldown != time.Hour {
		t.Fatalf("defaults incompletos: %+v", c)
	}
}

func TestParseTarget(t *testing.T) {
	for in, want := range map[string]Target{
		"claude":                   {"claude", ""},
		"agy:gemini-3.8-flash-low": {"agy", "gemini-3.8-flash-low"},
		" claude:opus ":            {"claude", "opus"},
	} {
		got, err := ParseTarget(in)
		if err != nil || got != want {
			t.Errorf("ParseTarget(%q) = %v, %v; quiero %v", in, got, err, want)
		}
	}
	if _, err := ParseTarget(":x"); err == nil {
		t.Error("esperaba error con proveedor vacío")
	}
}

func TestMerge(t *testing.T) {
	base, _ := Parse([]byte(`
default: [claude:sonnet]
quota_cooldown: 1h
disabled: [a]
rules: [{name: base, when: {kind: [code]}, use: [claude:sonnet]}]
`))
	over, _ := Parse([]byte(`
disabled: [b]
rules: [{name: mia, when: {kind: [code]}, use: [agy]}]
`))
	m := Merge(base, over)
	if m.Rules[0].Name != "mia" || m.Rules[1].Name != "base" {
		t.Errorf("las reglas del usuario deben ir primero: %+v", m.Rules)
	}
	if m.Default[0].String() != "claude:sonnet" || m.QuotaCooldown != time.Hour {
		t.Errorf("default/cooldown no deberían cambiar: %+v", m)
	}
	if len(m.Disabled) != 2 {
		t.Errorf("disabled debería sumarse: %v", m.Disabled)
	}
}

func TestValidateUnknownProvider(t *testing.T) {
	c, _ := Parse([]byte(`default: [openai:gpt]`))
	if err := c.Validate([]string{"claude", "agy"}); err == nil {
		t.Error("esperaba error por proveedor desconocido")
	}
}

func TestLoadProject(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // aislar del config real
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".batuta"), 0o755)
	os.WriteFile(filepath.Join(dir, ".batuta", "config.yaml"), []byte(`default: [agy]`), 0o644)
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Default[0].String() != "agy" || len(c.Sources) != 2 {
		t.Fatalf("config de proyecto no aplicada: %+v", c)
	}
}

func TestEnabledReactivates(t *testing.T) {
	base, _ := Parse([]byte(`disabled: [agy:x, agy:y]`))
	over, _ := Parse([]byte(`enabled: [agy:x]`))
	if m := Merge(base, over); len(m.Disabled) != 1 || m.Disabled[0] != "agy:y" {
		t.Fatalf("enabled debería reactivar agy:x: %v", m.Disabled)
	}
}

func TestEditAndAutoFixDefaults(t *testing.T) {
	c, err := Parse(defaultsYAML)
	if err != nil {
		t.Fatal(err)
	}
	if !c.EditDefault(true) || c.EditDefault(false) {
		t.Error("editar:auto debe activarse solo en repos git")
	}
	if c.AutoFixTries() != 2 {
		t.Errorf("autocorregir por defecto = %d", c.AutoFixTries())
	}
	zero := 0
	over := &Config{AutoFix: &zero, Edit: "si", Verify: []string{"make"}}
	m := Merge(c, over)
	if m.AutoFixTries() != 0 || !m.EditDefault(false) || len(m.Verify) != 1 {
		t.Errorf("merge: %+v", m)
	}
	if !m.IsDisabled(Target{Provider: "agy", Model: "claude-sonnet-4-6"}) {
		t.Error("claude de agy debe seguir desactivado")
	}
}

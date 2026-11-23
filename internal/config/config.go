// Package config carga la configuración de Batuta: valores por defecto
// embebidos + archivo global + archivo del proyecto (el más específico gana).
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

//go:embed defaults.yaml
var defaultsYAML []byte

// DefaultsYAML devuelve el YAML por defecto (para `batuta config init`).
func DefaultsYAML() []byte { return defaultsYAML }

// Target es un destino concreto: proveedor + modelo opcional.
type Target struct {
	Provider string
	Model    string // vacío = el por defecto de la CLI
}

// ParseTarget lee "proveedor" o "proveedor:modelo".
func ParseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	prov, model, _ := strings.Cut(s, ":")
	if prov == "" {
		return Target{}, fmt.Errorf("destino vacío: %q", s)
	}
	return Target{Provider: prov, Model: model}, nil
}

func (t Target) String() string {
	if t.Model == "" {
		return t.Provider
	}
	return t.Provider + ":" + t.Model
}

// UnmarshalYAML permite escribir destinos como texto en el YAML.
func (t *Target) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	v, err := ParseTarget(s)
	if err != nil {
		return err
	}
	*t = v
	return nil
}

// Match son las condiciones de una regla (todas deben cumplirse).
type Match struct {
	Kinds          []string `yaml:"kind"`
	Levels         []string `yaml:"level"` // dificultad (solo código): small, normal, hard, huge
	MinInputTokens int      `yaml:"min_input_tokens"`
}

// Rule asigna una cadena de destinos a un tipo de tarea.
type Rule struct {
	Name string   `yaml:"name"`
	When Match    `yaml:"when"`
	Use  []Target `yaml:"use"`
}

// Config es la configuración efectiva.
type Config struct {
	Default       []Target      `yaml:"default"`
	QuotaCooldown time.Duration `yaml:"quota_cooldown"`
	Disabled      []string      `yaml:"disabled"`
	Enabled       []string      `yaml:"enabled"` // reactiva algo desactivado en un nivel anterior
	Rules         []Rule        `yaml:"rules"`
	// Planner: IAs que dividen una petición grande en pasos (/plan).
	Planner []Target `yaml:"planner"`
	// LightMode: modo ligero (sin herramientas) en tareas de solo texto.
	LightMode *bool `yaml:"modo_ligero"`
	// StopAt: porcentaje de uso (de cualquier límite de la suscripción) a partir
	// del cual Batuta deja de usar esa IA hasta que se renueve. Por defecto 95.
	StopAt float64 `yaml:"parar_al"`
	// CacheHours: horas que se guardan los resultados de pasos de planes (0 = sin caché).
	CacheHours *int `yaml:"cache_horas"`
	// WarnTokens: si una tarea de Claude se estima por encima de esto, se pide
	// confirmación antes de lanzarla. 0 = 100.000 por defecto; -1 = nunca avisar.
	WarnTokens int `yaml:"aviso_tokens"`

	// Verify: comandos que comprueban que el código editado funciona (vacío = detectarlos:
	// go.mod → go build/vet/test, package.json → npm test, Cargo.toml → cargo test…).
	Verify []string `yaml:"verificar"`
	// AutoFix: veces que Batuta deja que la IA arregle sola un fallo de verificación
	// tras editar (0 = ninguna; por defecto 2).
	AutoFix *int `yaml:"autocorregir"`
	// Edit: "auto" (por defecto: activado solo en repos git, donde se puede deshacer),
	// "si" (siempre) o "no" (nunca) para el modo editar del chat.
	Edit string `yaml:"editar"`

	// Sources son los archivos que se han cargado (para mostrarlos).
	Sources []string `yaml:"-"`
}

// Paths devuelve las rutas global y de proyecto que se buscan.
func Paths(projectDir string) (global, project string) {
	if dir, err := os.UserConfigDir(); err == nil {
		global = filepath.Join(dir, "batuta", "config.yaml")
	}
	if projectDir != "" {
		project = filepath.Join(projectDir, ".batuta", "config.yaml")
	}
	return global, project
}

// Load carga defaults + global + proyecto.
func Load(projectDir string) (*Config, error) {
	cfg, err := Parse(defaultsYAML)
	if err != nil {
		return nil, fmt.Errorf("defaults: %w", err)
	}
	cfg.Sources = []string{"(por defecto)"}
	global, project := Paths(projectDir)
	for _, p := range []string{global, project} {
		if p == "" {
			continue
		}
		data, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		over, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		cfg = Merge(cfg, over)
		cfg.Sources = append(cfg.Sources, p)
	}
	return cfg, nil
}

// Parse lee un YAML de configuración (campos ausentes = vacíos).
func Parse(data []byte) (*Config, error) {
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Merge aplica `over` (más específico) sobre `base`:
//   - reglas de `over` van ANTES (más prioridad)
//   - default y quota_cooldown se sustituyen si `over` los define
//   - disabled se suma; enabled quita cosas de disabled (p.ej. reactivar
//     agy:claude-sonnet-4-6 si algún día tiene cuota)
func Merge(base, over *Config) *Config {
	out := *base
	out.Rules = append(append([]Rule{}, over.Rules...), base.Rules...)
	if len(over.Default) > 0 {
		out.Default = over.Default
	}
	if over.WarnTokens != 0 {
		out.WarnTokens = over.WarnTokens
	}
	if over.CacheHours != nil {
		out.CacheHours = over.CacheHours
	}
	if over.StopAt > 0 {
		out.StopAt = over.StopAt
	}
	if len(over.Verify) > 0 {
		out.Verify = over.Verify
	}
	if over.AutoFix != nil {
		out.AutoFix = over.AutoFix
	}
	if over.Edit != "" {
		out.Edit = over.Edit
	}
	if over.LightMode != nil {
		out.LightMode = over.LightMode
	}
	if len(over.Planner) > 0 {
		out.Planner = over.Planner
	}
	if over.QuotaCooldown > 0 {
		out.QuotaCooldown = over.QuotaCooldown
	}
	out.Disabled = nil
	for _, d := range append(append([]string{}, base.Disabled...), over.Disabled...) {
		if !slices.Contains(over.Enabled, d) && !slices.Contains(out.Disabled, d) {
			out.Disabled = append(out.Disabled, d)
		}
	}
	out.Sources = append([]string{}, base.Sources...)
	return &out
}

// Validate comprueba que todos los destinos usan proveedores conocidos.
func (c *Config) Validate(known []string) error {
	ok := map[string]bool{}
	for _, k := range known {
		ok[k] = true
	}
	check := func(where string, ts []Target) error {
		for _, t := range ts {
			if !ok[t.Provider] {
				return fmt.Errorf("%s: proveedor desconocido %q (conocidos: %s)", where, t.Provider, strings.Join(known, ", "))
			}
		}
		return nil
	}
	if err := check("default", c.Default); err != nil {
		return err
	}
	if err := check("planner", c.Planner); err != nil {
		return err
	}
	for _, r := range c.Rules {
		if len(r.Use) == 0 {
			return fmt.Errorf("regla %q: 'use' vacío", r.Name)
		}
		if err := check("regla "+r.Name, r.Use); err != nil {
			return err
		}
	}
	return nil
}

// LightModeOn indica si el modo ligero está activado (por defecto, sí).
func (c *Config) LightModeOn() bool { return c.LightMode == nil || *c.LightMode }

// CacheTTL: cuánto dura la caché (24 h por defecto; 0 la desactiva).
func (c *Config) CacheTTL() time.Duration {
	if c.CacheHours == nil {
		return 24 * time.Hour
	}
	return time.Duration(*c.CacheHours) * time.Hour
}

// WarnAt: umbral de aviso de gasto (0 = nunca).
func (c *Config) WarnAt() int {
	switch {
	case c.WarnTokens < 0:
		return 0
	case c.WarnTokens == 0:
		return 100000
	}
	return c.WarnTokens
}

// AutoFixTries: intentos de autocorrección (2 por defecto, 0 la desactiva).
func (c *Config) AutoFixTries() int {
	if c.AutoFix == nil {
		return 2
	}
	return max(0, *c.AutoFix)
}

// EditDefault dice si el modo editar arranca activado. inRepo: la carpeta es
// un repositorio git (con red de seguridad para deshacer).
func (c *Config) EditDefault(inRepo bool) bool {
	switch strings.ToLower(c.Edit) {
	case "si", "sí", "yes", "true", "on":
		return true
	case "no", "false", "off":
		return false
	}
	return inRepo
}

// IsDisabled dice si un destino (o su proveedor entero) está desactivado.
func (c *Config) IsDisabled(t Target) bool {
	return slices.Contains(c.Disabled, t.Provider) || slices.Contains(c.Disabled, t.String())
}

package orchestrator

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/router"
)

//go:embed flows/*.yaml
var builtinFlows embed.FS

// Flow es una receta de pasos reutilizable (archivo YAML).
type Flow struct {
	Name        string     `yaml:"name"`
	Description string     `yaml:"description"`
	Steps       []FlowStep `yaml:"steps"`
	Source      string     `yaml:"-"` // "incluido" o la ruta del archivo
}

// FlowStep es un paso dentro de un flujo.
type FlowStep struct {
	ID     string          `yaml:"id"`
	Title  string          `yaml:"title"`
	Kind   string          `yaml:"kind"`
	Use    []config.Target `yaml:"use"`
	Needs  []string        `yaml:"needs"`
	Files  bool            `yaml:"files"`
	Edits  bool            `yaml:"edits"`
	Show   bool            `yaml:"show"`
	Prompt string          `yaml:"prompt"`
}

// FlowDirs: dónde se buscan flujos del usuario (además de los incluidos).
// Un flujo del usuario con el mismo nombre sustituye al incluido.
func FlowDirs(workDir string) []string {
	var dirs []string
	if d, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(d, "batuta", "flujos"))
	}
	if workDir != "" {
		dirs = append(dirs, filepath.Join(workDir, ".batuta", "flujos"))
	}
	return dirs
}

// LoadFlows carga los flujos incluidos y los del usuario.
func LoadFlows(workDir string) ([]Flow, error) {
	byName := map[string]Flow{}
	entries, _ := fs.ReadDir(builtinFlows, "flows")
	for _, e := range entries {
		b, err := builtinFlows.ReadFile("flows/" + e.Name())
		if err != nil {
			return nil, err
		}
		f, err := ParseFlow(b)
		if err != nil {
			return nil, fmt.Errorf("flujo incluido %s: %w", e.Name(), err)
		}
		f.Source = "incluido"
		byName[f.Name] = f
	}
	for _, dir := range FlowDirs(workDir) {
		files, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range files {
			if e.IsDir() || !(strings.HasSuffix(e.Name(), ".yaml") || strings.HasSuffix(e.Name(), ".yml")) {
				continue
			}
			path := filepath.Join(dir, e.Name())
			b, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			f, err := ParseFlow(b)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			f.Source = path
			byName[f.Name] = f
		}
	}
	out := make([]Flow, 0, len(byName))
	for _, f := range byName {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ParseFlow lee y valida un flujo.
func ParseFlow(b []byte) (Flow, error) {
	var f Flow
	if err := yaml.Unmarshal(b, &f); err != nil {
		return f, err
	}
	if f.Name == "" {
		return f, fmt.Errorf("falta 'name'")
	}
	for i, st := range f.Steps {
		if strings.TrimSpace(st.Prompt) == "" {
			return f, fmt.Errorf("el paso %d (%q) no tiene 'prompt'", i+1, st.ID)
		}
		if st.Kind == "" {
			return f, fmt.Errorf("el paso %d (%q) no tiene 'kind' (read, write, academic, code, review, plan, simple)", i+1, st.ID)
		}
	}
	if _, err := f.Plan("prueba", nil, ""); err != nil {
		return f, err
	}
	return f, nil
}

// FindFlow busca un flujo por nombre.
func FindFlow(flows []Flow, name string) (Flow, bool) {
	for _, f := range flows {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return Flow{}, false
}

// Plan convierte el flujo en un plan para una petición concreta.
func (f Flow) Plan(goal string, files []string, workDir string) (*Plan, error) {
	abs, size, err := statFiles(files, workDir)
	if err != nil {
		return nil, err
	}
	p := &Plan{Goal: goal, Source: "flujo " + f.Name, Files: abs, FileBytes: size}
	for _, st := range f.Steps {
		p.Steps = append(p.Steps, &Step{
			ID: st.ID, Title: st.Title, Kind: router.Kind(st.Kind), Prompt: st.Prompt,
			Use: st.Use, Needs: st.Needs, Files: st.Files, Edits: st.Edits, Show: st.Show,
		})
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return p, nil
}

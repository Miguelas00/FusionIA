// Package orchestrator divide un trabajo grande en pasos y los reparte entre
// varias IAs: cada paso va a la IA que mejor y más barato lo hace, y recibe
// los resultados de los pasos anteriores (no el material completo).
//
// Un plan sale de un flujo predefinido (memoria, investigar, programar…) o
// del planificador automático (/plan). El usuario lo aprueba antes de ejecutar.
package orchestrator

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/router"
)

// MaxSteps: más pasos = más llamadas = más cuota. Se limita a propósito.
const MaxSteps = 8

// Step es un paso del plan.
type Step struct {
	ID     string
	Title  string
	Kind   router.Kind
	Prompt string
	Use    []config.Target // IAs preferidas por el flujo (opcional)
	Needs  []string        // pasos cuyo resultado necesita
	Files  bool            // recibe los archivos adjuntos
	Edits  bool            // puede editar archivos del proyecto
	Show   bool            // su resultado se enseña completo al terminar

	Decision router.Decision // IA asignada (Chain[0]) y alternativas
}

// Light: el paso es solo texto (no lee ni edita archivos y no es de leer,
// programar o revisar): va en modo ligero, sin herramientas.
func (s *Step) Light() bool {
	if s.Files || s.Edits {
		return false
	}
	switch s.Kind {
	case router.KindRead, router.KindCode, router.KindReview:
		return false
	}
	return true
}

// Target es la IA asignada al paso.
func (s *Step) Target() config.Target {
	if len(s.Decision.Chain) == 0 {
		return config.Target{}
	}
	return s.Decision.Chain[0]
}

// Plan es un trabajo dividido en pasos.
type Plan struct {
	Goal      string   // lo que pidió el usuario
	Source    string   // "flujo memoria", "plan automático"…
	Files     []string // adjuntos (rutas absolutas)
	FileBytes int64
	Steps     []*Step
	NoCache   bool // no reutilizar resultados guardados (rehacer todo)
}

var knownKinds = []router.Kind{router.KindRead, router.KindPlan, router.KindWrite, router.KindAcademic,
	router.KindCode, router.KindReview, router.KindSimple, router.KindGeneral}

// Validate comprueba ids, dependencias y que no haya ciclos.
func (p *Plan) Validate() error {
	if len(p.Steps) == 0 {
		return fmt.Errorf("el plan no tiene pasos")
	}
	if len(p.Steps) > MaxSteps {
		return fmt.Errorf("el plan tiene %d pasos (máximo %d)", len(p.Steps), MaxSteps)
	}
	ids := map[string]bool{}
	for _, s := range p.Steps {
		if s.ID == "" {
			return fmt.Errorf("hay un paso sin id")
		}
		if ids[s.ID] {
			return fmt.Errorf("id de paso repetido: %q", s.ID)
		}
		ids[s.ID] = true
		if !slices.Contains(knownKinds, s.Kind) {
			s.Kind = router.KindGeneral
		}
		if s.Title == "" {
			s.Title = s.ID
		}
	}
	for _, s := range p.Steps {
		for _, n := range s.Needs {
			if !ids[n] {
				return fmt.Errorf("el paso %q necesita %q, que no existe", s.ID, n)
			}
		}
	}
	if _, err := p.order(); err != nil {
		return err
	}
	if !slices.ContainsFunc(p.Steps, func(s *Step) bool { return s.Show }) {
		p.Steps[len(p.Steps)-1].Show = true
	}
	return nil
}

// order devuelve los pasos en un orden válido (dependencias antes),
// respetando el orden en que se declararon cuando se puede.
func (p *Plan) order() ([]*Step, error) {
	done := map[string]bool{}
	var out []*Step
	for len(out) < len(p.Steps) {
		progress := false
		for _, s := range p.Steps {
			if done[s.ID] {
				continue
			}
			ready := true
			for _, n := range s.Needs {
				if !done[n] {
					ready = false
					break
				}
			}
			if ready {
				done[s.ID] = true
				out = append(out, s)
				progress = true
			}
		}
		if !progress {
			return nil, fmt.Errorf("el plan tiene dependencias en círculo")
		}
	}
	return out, nil
}

// Assign elige la IA de cada paso con las reglas del router (respeta
// desactivados, cuotas y las preferencias del flujo).
func (p *Plan) Assign(r *router.Router) error {
	fileTokens := router.EstimateTokens(p.FileBytes)
	for _, s := range p.Steps {
		tokens := router.EstimateTokens(int64(len(s.Prompt)))
		if s.Files {
			tokens += fileTokens
		}
		d, err := r.ForKind(s.Kind, tokens, s.Use)
		if err != nil {
			return fmt.Errorf("paso %q: %w", s.Title, err)
		}
		s.Decision = d
	}
	return nil
}

// SetTarget fija a mano la IA de un paso (desde la pantalla de aprobación).
func (s *Step) SetTarget(t config.Target) {
	s.Decision = router.Decision{Kind: s.Kind, Rule: "elegida por ti", Forced: true, Chain: []config.Target{t}}
}

// CostSummary resume cuántas llamadas hará cada IA, para que el usuario
// vea el gasto antes de aprobar: "3 pasos · Claude: 1 (opus) · Gemini: 2".
func (p *Plan) CostSummary() string {
	byProv := map[string][]string{}
	for _, s := range p.Steps {
		t := s.Target()
		byProv[t.Provider] = append(byProv[t.Provider], shortModel(t.Model))
	}
	provs := make([]string, 0, len(byProv))
	for k := range byProv {
		provs = append(provs, k)
	}
	sort.Strings(provs)
	parts := []string{fmt.Sprintf("%d pasos", len(p.Steps))}
	for _, prov := range provs {
		name := map[string]string{"claude": "Claude", "agy": "Gemini/agy"}[prov]
		if name == "" {
			name = prov
		}
		parts = append(parts, fmt.Sprintf("%s: %d (%s)", name, len(byProv[prov]), strings.Join(dedupe(byProv[prov]), ", ")))
	}
	return strings.Join(parts, " · ")
}

// Index devuelve la posición de un paso por id (-1 si no existe).
func (p *Plan) Index(id string) int {
	return slices.IndexFunc(p.Steps, func(s *Step) bool { return s.ID == id })
}

func shortModel(m string) string {
	if i := strings.Index(m, "flash-"); i >= 0 {
		return m[i:]
	}
	if m == "" {
		return "por defecto"
	}
	return m
}

func dedupe(xs []string) []string {
	var out []string
	for _, x := range xs {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// statFiles: rutas absolutas y tamaño total de los adjuntos.
func statFiles(files []string, workDir string) ([]string, int64, error) {
	var abs []string
	var total int64
	for _, f := range files {
		p := f
		if !filepath.IsAbs(p) {
			p = filepath.Join(workDir, p)
		}
		st, err := os.Stat(p)
		if err != nil {
			return nil, 0, fmt.Errorf("no se puede leer el adjunto: %w", err)
		}
		if st.IsDir() {
			return nil, 0, fmt.Errorf("%s es una carpeta: adjunta archivos", f)
		}
		abs = append(abs, p)
		total += st.Size()
	}
	return abs, total, nil
}

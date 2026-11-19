package orchestrator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/Miguelas00/FusionIA/internal/app"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/runner"
)

// stepTimeout: tiempo máximo por paso.
const stepTimeout = 20 * time.Minute

// maxInlineChars: hasta este tamaño, el resultado de un paso anterior va
// dentro del prompt; si es más largo se recorta y se indica el archivo.
const maxInlineChars = 24000

// StepResult es lo que produjo un paso.
type StepResult struct {
	Step *Step
	Res  *runner.Result
	Err  error
	File string // dónde se guardó su salida
}

// Run es una ejecución de un plan.
type Run struct {
	Dir     string // .batuta/runs/<fecha>-<título>
	Results []StepResult
}

// Hooks avisan del progreso (para la TUI o la CLI). Todos opcionales.
type Hooks struct {
	OnStepStart func(i int, s *Step)
	OnEvent     func(i int, t config.Target, e provider.Event)
	OnFallback  func(i int, from config.Target, err error)
	OnStepDone  func(i int, r StepResult)
}

// Execute ejecuta el plan paso a paso, guardando cada resultado en disco.
// Si un paso falla, se para y devuelve lo hecho hasta ahí.
func Execute(ctx context.Context, a *app.App, p *Plan, h Hooks) (*Run, error) {
	order, err := p.order()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(a.WorkDir, ".batuta", "runs", time.Now().Format("20060102-150405")+"-"+slug(p.Goal))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	_ = os.WriteFile(filepath.Join(dir, "plan.md"), []byte(p.Markdown()), 0o644)

	run := &Run{Dir: dir}
	outputs := map[string]StepResult{}
	for n, s := range order {
		i := p.Index(s.ID)
		if h.OnStepStart != nil {
			h.OnStepStart(i, s)
		}
		task := app.Task{Prompt: s.Prompt, FullPrompt: p.stepPrompt(n, s, outputs), AllowEdits: s.Edits}
		if s.Files {
			task.Files = p.Files
			for _, f := range p.Files {
				if d := filepath.Dir(f); !contains(task.Dirs, d) {
					task.Dirs = append(task.Dirs, d)
				}
			}
		}
		res, err := a.Run(ctx, task, s.Decision, app.RunOptions{
			Timeout: stepTimeout,
			OnEvent: func(t config.Target, e provider.Event) {
				if h.OnEvent != nil {
					h.OnEvent(i, t, e)
				}
			},
			OnFallback: func(from config.Target, err error) {
				if h.OnFallback != nil {
					h.OnFallback(i, from, err)
				}
			},
		})
		r := StepResult{Step: s, Res: res, Err: err}
		if err == nil {
			r.File = filepath.Join(dir, fmt.Sprintf("%02d-%s.md", n+1, slug(s.ID)))
			_ = os.WriteFile(r.File, []byte(res.Text), 0o644)
		}
		run.Results = append(run.Results, r)
		outputs[s.ID] = r
		if h.OnStepDone != nil {
			h.OnStepDone(i, r)
		}
		if err != nil {
			return run, fmt.Errorf("paso «%s»: %w", s.Title, err)
		}
	}
	return run, nil
}

// stepPrompt arma el prompt de un paso: su tarea + resultados que necesita.
func (p *Plan) stepPrompt(n int, s *Step, outputs map[string]StepResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Estás haciendo el paso %d de %d («%s») de un trabajo más grande coordinado por Batuta.\n", n+1, len(p.Steps), s.Title)
	fmt.Fprintf(&b, "Petición original del usuario: «%s»\n\n", p.Goal)
	b.WriteString("Tu tarea:\n")
	b.WriteString(strings.TrimSpace(strings.ReplaceAll(s.Prompt, "{{peticion}}", p.Goal)))
	b.WriteString("\n")
	for _, id := range s.Needs {
		r, ok := outputs[id]
		if !ok || r.Res == nil {
			continue
		}
		text := r.Res.Text
		if len(text) > maxInlineChars {
			text = text[:maxInlineChars] + fmt.Sprintf("\n…(recortado; el resultado completo está en %s)", r.File)
		}
		fmt.Fprintf(&b, "\n=== Resultado del paso «%s» ===\n%s\n=== Fin del paso «%s» ===\n", r.Step.Title, text, r.Step.Title)
	}
	if s.Files && len(p.Files) > 0 {
		b.WriteString("\nArchivos adjuntos (léelos tú directamente desde el disco; céntrate en ellos):\n- ")
		b.WriteString(strings.Join(p.Files, "\n- "))
		b.WriteString("\n")
	}
	return b.String()
}

// Markdown describe el plan (se guarda como plan.md en la carpeta del run).
func (p *Plan) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Plan: %s\n\n", p.Goal)
	fmt.Fprintf(&b, "- Origen: %s\n- %s\n", p.Source, p.CostSummary())
	if len(p.Files) > 0 {
		fmt.Fprintf(&b, "- Adjuntos: %s\n", strings.Join(p.Files, ", "))
	}
	b.WriteString("\n")
	for i, s := range p.Steps {
		fmt.Fprintf(&b, "## %d. %s → %s\n\n", i+1, s.Title, s.Target())
		if len(s.Needs) > 0 {
			fmt.Fprintf(&b, "Usa: %s\n\n", strings.Join(s.Needs, ", "))
		}
		b.WriteString(strings.TrimSpace(s.Prompt) + "\n\n")
	}
	return b.String()
}

// slug: "Haz la memoria de Redes" → "haz-la-memoria-de-redes" (máx. 40).
func slug(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ñ", "n", "ü", "u").Replace(s)
	var b strings.Builder
	dash := false
	for _, r := range s {
		if unicode.IsLetter(r) && r < 128 || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 40 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "tarea"
	}
	return out
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

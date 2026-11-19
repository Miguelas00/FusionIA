package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Miguelas00/FusionIA/internal/app"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/runner"
)

// planSchema obliga al planificador a responder con pasos bien formados.
const planSchema = `{"type":"object","properties":{"steps":{"type":"array","minItems":1,"maxItems":5,"items":{"type":"object","properties":{"id":{"type":"string"},"title":{"type":"string"},"kind":{"type":"string","enum":["read","plan","write","academic","code","review","simple"]},"instruction":{"type":"string"},"needs":{"type":"array","items":{"type":"string"}},"uses_files":{"type":"boolean"},"edits_files":{"type":"boolean"}},"required":["id","title","kind","instruction","needs","uses_files","edits_files"]}}},"required":["steps"]}`

const plannerPrompt = `Eres el planificador de Batuta, que reparte un trabajo entre varias IAs.
IMPORTANTE: tu ÚNICA tarea es devolver el plan. NO hagas el trabajo, NO busques información, NO leas
archivos y NO uses ninguna herramienta. Responde directamente con el JSON del plan.

Divide la petición del usuario en el MENOR número de pasos posible (entre 1 y 5): cada paso es una llamada
a una IA y gasta cuota. Si se puede hacer bien en 1 o 2 pasos, no uses más.

Tipos de paso (kind) y quién los hace:
- read: leer/analizar material o código, resumir, investigar, buscar información. Lo hace Gemini (barato).
- academic: redactar memorias, prácticas o trabajos de universidad. Claude Opus (caro: como mucho 1 paso).
- write: redactar textos (informes, emails, documentos). Claude Sonnet.
- code: programar o modificar código del proyecto. Claude Sonnet.
- plan: diseñar una solución o arquitectura compleja. Claude Opus (caro: úsalo solo si de verdad hace falta).
- review: revisar el resultado de otro paso. Gemini.
- simple: tareas triviales. Gemini.

Reglas:
- Si hay archivos adjuntos o código que leer, el primer paso es "read" y debe extraer TODO lo que los
  siguientes pasos necesiten, para que no tengan que volver a leer el material (así se ahorra).
- "instruction": qué debe hacer ese paso, autocontenida, concreta y en español.
- "needs": ids de los pasos cuyos resultados necesita (los recibirá en su prompt).
- "uses_files": true solo si ese paso necesita leer los archivos adjuntos o el código.
- "edits_files": true solo si ese paso debe modificar archivos del proyecto.
- Ids cortos en minúscula (p.ej. "leer", "redactar"). No añadas pasos de "entregar" ni "presentar".

Petición del usuario: «%s»
Archivos adjuntos: %s`

type plannedStep struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Kind        string   `json:"kind"`
	Instruction string   `json:"instruction"`
	Needs       []string `json:"needs"`
	UsesFiles   bool     `json:"uses_files"`
	EditsFiles  bool     `json:"edits_files"`
}

// AutoPlan pide a la IA planificadora (Gemini por defecto) que divida la
// petición en pasos, y luego Batuta asigna la IA de cada paso con sus reglas.
func AutoPlan(ctx context.Context, a *app.App, goal string, files []string) (*Plan, *runner.Result, error) {
	abs, size, err := statFiles(files, a.WorkDir)
	if err != nil {
		return nil, nil, err
	}
	names := "ninguno"
	if len(abs) > 0 {
		var ns []string
		for _, f := range abs {
			ns = append(ns, filepath.Base(f))
		}
		names = strings.Join(ns, ", ")
	}
	planners := a.Cfg.Planner
	if len(planners) == 0 {
		planners = []config.Target{{Provider: "agy", Model: "gemini-3.8-flash-high"}}
	}
	d, err := a.Router.ForTargets(router.KindPlan, "planificador", planners)
	if err != nil {
		return nil, nil, fmt.Errorf("planificador: %w", err)
	}
	// Carpeta vacía: el planificador no tiene nada que explorar (más rápido y barato).
	empty, err := os.MkdirTemp("", "batuta-plan-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(empty)
	task := app.Task{
		Prompt:     goal,
		FullPrompt: fmt.Sprintf(plannerPrompt, goal, names),
		JSONSchema: planSchema,
		WorkDir:    empty,
		Light:      true, // planificar es solo texto
		Cacheable:  true,
	}
	// Hasta 2 intentos: si la respuesta no se puede leer, se pide otra vez
	// (con Flash Low cuesta ~11k tokens y unos segundos).
	var res *runner.Result
	var steps []plannedStep
	for attempt := 1; attempt <= 2; attempt++ {
		r, err := a.Run(ctx, task, d, app.RunOptions{Timeout: 5 * time.Minute})
		if err != nil {
			return nil, res, fmt.Errorf("planificador: %w", err)
		}
		if res != nil {
			r.Usage.InputTokens += res.Usage.Total() // sumar el gasto del intento anterior
		}
		res = r
		if steps, err = ParsePlannedSteps(r.Text); err == nil {
			break
		}
		if attempt == 2 {
			return nil, res, err
		}
	}
	p := &Plan{Goal: goal, Source: "plan automático", Files: abs, FileBytes: size}
	for _, s := range steps {
		p.Steps = append(p.Steps, &Step{
			ID: s.ID, Title: s.Title, Kind: router.Kind(s.Kind), Prompt: s.Instruction,
			Needs: s.Needs, Files: s.UsesFiles && len(abs) > 0, Edits: s.EditsFiles,
		})
	}
	if err := p.Validate(); err != nil {
		return nil, res, fmt.Errorf("el planificador devolvió un plan no válido: %w", err)
	}
	return p, res, nil
}

// ParsePlannedSteps lee la respuesta JSON del planificador. Es tolerante:
// acepta ```json …```, texto antes o después, una lista de pasos suelta o
// varios pasos seguidos separados por comas.
func ParsePlannedSteps(text string) ([]plannedStep, error) {
	t := strings.TrimSpace(text)
	t = strings.TrimPrefix(t, "```json")
	t = strings.TrimPrefix(t, "```")
	if i := strings.LastIndex(t, "```"); i >= 0 {
		t = t[:i]
	}
	t = strings.TrimSpace(t)

	// 1. {"steps": [...]} (lo normal); se ignora lo que venga detrás.
	if i := strings.Index(t, "{"); i >= 0 {
		var out struct {
			Steps []plannedStep `json:"steps"`
		}
		if err := json.NewDecoder(strings.NewReader(t[i:])).Decode(&out); err == nil && len(out.Steps) > 0 {
			return out.Steps, nil
		}
	}
	// 2. [ {...}, {...} ] o {...}, {...}: una lista de pasos.
	for _, cand := range []string{t, "[" + t + "]"} {
		if i := strings.Index(cand, "["); i >= 0 {
			var steps []plannedStep
			if err := json.NewDecoder(strings.NewReader(cand[i:])).Decode(&steps); err == nil && len(steps) > 0 && steps[0].ID != "" {
				return steps, nil
			}
		}
	}
	return nil, fmt.Errorf("el planificador no devolvió un plan legible")
}

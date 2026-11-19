// Package agy es el adaptador para la CLI de Google Antigravity (`agy`).
// Con la suscripción de Google da acceso a Gemini Flash y también a
// modelos de Claude y GPT-OSS (con la cuota de Google).
package agy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Miguelas00/FusionIA/internal/provider"
)

const bin = "agy"

type Agy struct{}

func New() *Agy { return &Agy{} }

func (a *Agy) Name() string { return "agy" }

func (a *Agy) Available(ctx context.Context) error { return provider.LookPath(bin) }

func (a *Agy) Models(ctx context.Context) ([]provider.Model, error) {
	out, err := provider.Exec(ctx, "", "", bin, "models")
	if err != nil {
		return nil, err
	}
	return ParseModels(out), nil
}

func (a *Agy) Run(ctx context.Context, req provider.Request) (*provider.Response, error) {
	ctx, cancel := withTimeout(ctx, req.Timeout)
	defer cancel()
	start := time.Now()
	out, err := provider.Exec(ctx, req.WorkDir, "", bin, args(req, "json")...)
	if err != nil {
		return nil, err
	}
	resp, err := Parse(out)
	if err != nil {
		return nil, err
	}
	resp.Model = req.Model
	resp.Duration = time.Since(start)
	return resp, nil
}

// RunStream es Run pero avisando de cada trozo de respuesta según llega.
func (a *Agy) RunStream(ctx context.Context, req provider.Request, onEvent func(provider.Event)) (*provider.Response, error) {
	ctx, cancel := withTimeout(ctx, req.Timeout)
	defer cancel()
	start := time.Now()
	var final *provider.Response
	var parseErr error
	err := provider.ExecLines(ctx, req.WorkDir, "", func(line []byte) {
		ev, resp, err := ParseStreamLine(line)
		switch {
		case err != nil:
			parseErr = err
		case resp != nil:
			final = resp
		case ev != nil:
			onEvent(*ev)
		}
	}, bin, args(req, "stream-json")...)
	if err != nil {
		return nil, err
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if final == nil {
		return nil, fmt.Errorf("agy: la respuesta terminó sin resultado")
	}
	final.Model = req.Model
	final.Duration = time.Since(start)
	return final, nil
}

// args: agy NO lee el prompt de stdin; hay que pegarlo al flag
// (--print=<prompt>). Al ir en un único argumento, un prompt que empiece por
// "-" no se confunde con otro flag.
func args(req provider.Request, format string) []string {
	prompt := req.Prompt
	if req.AllowEdits && !req.ReadOnly {
		prompt += editRules
	}
	a := []string{"--print=" + prompt, "--output-format", format}
	if req.Model != "" {
		a = append(a, "--model", req.Model)
	}
	if req.SessionID != "" {
		a = append(a, "--conversation", req.SessionID)
	}
	if req.ReadOnly {
		a = append(a, "--mode", "plan")
	}
	if req.AllowEdits && !req.ReadOnly {
		a = append(a, "--mode", "accept-edits", "--settings", safeSettings)
	}
	if req.JSONSchema != "" {
		a = append(a, "--json-schema", req.JSONSchema)
	}
	for _, d := range req.AddDirs {
		a = append(a, "--add-dir", d)
	}
	return a
}

// editRules se añade al prompt cuando agy puede editar. En modo no interactivo
// agy NO puede pedir permiso para ejecutar comandos y, si lo intenta, se
// detiene sin respuesta (verificado: "ls -la && go test" → abortado). Así que se
// le dice que solo lea y edite archivos: Batuta compila y prueba después y le
// devuelve el error si algo falla.
const editRules = "\n\n[Reglas de Batuta: edita los archivos directamente con tus herramientas de leer y editar archivos. " +
	"NO ejecutes comandos de terminal (no tienes permiso): Batuta compilará y ejecutará los tests por ti al terminar y, " +
	"si algo falla, te devolverá el error. Al acabar, resume en 1-2 frases qué cambiaste.]"

// safeSettings (solo para esta ejecución, no se guarda): comandos de solo
// lectura que agy puede lanzar sin preguntar. NO es --dangerously-skip-permissions.
const safeSettings = `{"permissions":{"allow":["command(ls)","command(ls .*)","command(cat .*)","command(head .*)",` +
	`"command(tail .*)","command(wc .*)","command(pwd)","command(grep .*)","command(git status.*)","command(git diff.*)","command(git log.*)"]}}`

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d > 0 {
		return context.WithTimeout(ctx, d)
	}
	return context.WithCancel(ctx)
}

// ParseStreamLine interpreta una línea de `--output-format stream-json`.
func ParseStreamLine(line []byte) (*provider.Event, *provider.Response, error) {
	var head struct {
		Event      string          `json:"event"`
		Result     json.RawMessage `json:"result"`
		StepUpdate struct {
			State     string `json:"state"`
			StepType  string `json:"step_type"`
			TextDelta string `json:"text_delta"`
		} `json:"step_update"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return nil, nil, nil
	}
	switch head.Event {
	case "step_update":
		su := head.StepUpdate
		if su.StepType == "agent_response" {
			if su.TextDelta != "" {
				return &provider.Event{Text: su.TextDelta}, nil, nil
			}
			return nil, nil, nil
		}
		if su.State == "ACTIVE" && su.StepType != "user_input" && su.StepType != "" {
			return &provider.Event{Activity: stepLabel(su.StepType)}, nil, nil
		}
	case "result":
		resp, err := Parse(head.Result)
		return nil, resp, err
	}
	return nil, nil, nil
}

// stepLabel traduce los pasos de agy a algo legible.
func stepLabel(step string) string {
	s := strings.ToLower(step)
	switch {
	case strings.Contains(s, "view_file"), strings.Contains(s, "read"):
		return "leyendo archivos"
	case strings.Contains(s, "search"), strings.Contains(s, "grep"), strings.Contains(s, "find"):
		return "buscando"
	case strings.Contains(s, "write"), strings.Contains(s, "replace"), strings.Contains(s, "edit"):
		return "editando archivos"
	case strings.Contains(s, "command"):
		return "ejecutando comandos"
	case strings.Contains(s, "think"), strings.Contains(s, "plan"):
		return "pensando"
	}
	return strings.ReplaceAll(s, "_", " ")
}

// result es la salida de `agy -p ... --output-format json`.
type result struct {
	ConversationID string `json:"conversation_id"`
	Status         string `json:"status"`
	Response       string `json:"response"`
	// DeniedActions: herramientas que agy quiso usar y no pudo (no puede pedir permiso en modo --print).
	DeniedActions []struct {
		Action      string `json:"action"`
		DisplayName string `json:"display_name"`
	} `json:"denied_actions"`
	Usage struct {
		InputTokens    int `json:"input_tokens"`
		OutputTokens   int `json:"output_tokens"`
		ThinkingTokens int `json:"thinking_tokens"`
		CacheReadTok   int `json:"cache_read_tokens"`
	} `json:"usage"`
}

// Parse convierte la salida JSON de agy en una Response.
func Parse(out []byte) (*provider.Response, error) {
	var r result
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("agy: JSON inesperado: %w", err)
	}
	if r.Status != "SUCCESS" {
		low := strings.ToLower(r.Response + " " + r.Status)
		if strings.Contains(low, "quota") || strings.Contains(low, "limit") {
			return nil, fmt.Errorf("agy: %w: %s", provider.ErrQuota, r.Response)
		}
		return nil, fmt.Errorf("agy: estado %q: %s", r.Status, r.Response)
	}
	text := strings.TrimRight(r.Response, "\n")
	if text == "" && len(r.DeniedActions) > 0 {
		// Quiso ejecutar un comando y se detuvo. Lo editado hasta ahí se conserva y Batuta lo verifica.
		text = "_agy intentó usar «" + r.DeniedActions[0].DisplayName + "», que no puede aprobar en modo no interactivo, y se detuvo sin respuesta. " +
			"Lo que haya editado se conserva; Batuta lo verifica a continuación._"
	}
	return &provider.Response{
		Provider:  "agy",
		Text:      text,
		SessionID: r.ConversationID,
		Usage: provider.Usage{
			InputTokens:     r.Usage.InputTokens,
			OutputTokens:    r.Usage.OutputTokens,
			ThinkingTokens:  r.Usage.ThinkingTokens,
			CacheReadTokens: r.Usage.CacheReadTok,
		},
	}, nil
}

// ParseModels lee la salida de `agy models` (líneas "id<TAB>nombre").
func ParseModels(out []byte) []provider.Model {
	var models []provider.Model
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		id, name, ok := strings.Cut(sc.Text(), "\t")
		if !ok || strings.TrimSpace(id) == "" {
			continue // p.ej. la línea "Fetching available models..."
		}
		models = append(models, provider.Model{ID: strings.TrimSpace(id), Name: strings.TrimSpace(name)})
	}
	return models
}

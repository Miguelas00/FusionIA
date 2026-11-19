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
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	// agy NO lee el prompt de stdin: hay que pegarlo al flag (--print=<prompt>).
	// Al ir en un único argumento, un prompt que empiece por "-" no se
	// confunde con otro flag.
	args := []string{"--print=" + req.Prompt, "--output-format", "json"}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.SessionID != "" {
		args = append(args, "--conversation", req.SessionID)
	}
	if req.ReadOnly {
		args = append(args, "--mode", "plan")
	}
	for _, d := range req.AddDirs {
		args = append(args, "--add-dir", d)
	}

	start := time.Now()
	out, err := provider.Exec(ctx, req.WorkDir, "", bin, args...)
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

// result es la salida de `agy -p ... --output-format json`.
type result struct {
	ConversationID string `json:"conversation_id"`
	Status         string `json:"status"`
	Response       string `json:"response"`
	Usage          struct {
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
	return &provider.Response{
		Provider:  "agy",
		Text:      strings.TrimRight(r.Response, "\n"),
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

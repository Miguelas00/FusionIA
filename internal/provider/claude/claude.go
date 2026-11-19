// Package claude es el adaptador para Claude Code (`claude`), usando la
// suscripción Pro/Max del usuario a través de la CLI oficial.
package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Miguelas00/FusionIA/internal/provider"
)

const bin = "claude"

type Claude struct {
	once   sync.Once
	subErr error
}

func New() *Claude { return &Claude{} }

func (c *Claude) Name() string { return "claude" }

// Available comprueba que `claude` está instalado Y que usa la suscripción.
func (c *Claude) Available(ctx context.Context) error {
	if err := provider.LookPath(bin); err != nil {
		return err
	}
	return c.checkSubscription(ctx)
}

// checkSubscription (REGLA Nº 1): solo se permite usar Claude Code si la
// sesión es la de claude.ai (suscripción Pro/Max). Si estuviera configurado
// con clave de API, Bedrock, Vertex, etc., se bloquea. Se comprueba una vez
// por ejecución.
func (c *Claude) checkSubscription(ctx context.Context) error {
	c.once.Do(func() {
		out, err := provider.Exec(ctx, "", "", bin, "auth", "status")
		if err != nil {
			c.subErr = fmt.Errorf("claude: no se pudo comprobar la sesión: %w", err)
			return
		}
		c.subErr = ParseAuthStatus(out)
	})
	return c.subErr
}

// ParseAuthStatus valida la salida JSON de `claude auth status`.
func ParseAuthStatus(out []byte) error {
	var st struct {
		LoggedIn         bool   `json:"loggedIn"`
		AuthMethod       string `json:"authMethod"`
		APIProvider      string `json:"apiProvider"`
		SubscriptionType string `json:"subscriptionType"`
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return fmt.Errorf("claude: respuesta de `auth status` inesperada: %w", err)
	}
	if !st.LoggedIn {
		return fmt.Errorf("claude: %w (abre `claude` e inicia sesión con tu cuenta)", provider.ErrAuth)
	}
	if st.AuthMethod != "claude.ai" || st.APIProvider != "firstParty" || st.SubscriptionType == "" {
		return fmt.Errorf("claude: %w (método %q, proveedor %q): inicia sesión con tu suscripción usando `claude /login`",
			provider.ErrPaidAPI, st.AuthMethod, st.APIProvider)
	}
	return nil
}

// Models: Claude Code no tiene subcomando para listar modelos; acepta alias.
func (c *Claude) Models(ctx context.Context) ([]provider.Model, error) {
	return []provider.Model{
		{ID: "opus", Name: "Claude Opus (alias)"},
		{ID: "sonnet", Name: "Claude Sonnet (alias)"},
		{ID: "haiku", Name: "Claude Haiku (alias)"},
	}, nil
}

func (c *Claude) Run(ctx context.Context, req provider.Request) (*provider.Response, error) {
	if err := c.Available(ctx); err != nil {
		return nil, err // nunca ejecutar si no es con la suscripción
	}
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	// El prompt va por stdin: no aparece en `ps` y no hay límite de longitud de argumento.
	args := []string{"-p", "--output-format", "json"}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	}
	if req.ReadOnly {
		args = append(args, "--permission-mode", "plan")
	}
	for _, d := range req.AddDirs {
		args = append(args, "--add-dir", d)
	}

	start := time.Now()
	out, err := provider.Exec(ctx, req.WorkDir, req.Prompt, bin, args...)
	if err != nil {
		return nil, err
	}
	resp, err := Parse(out)
	if err != nil {
		return nil, err
	}
	resp.Duration = time.Since(start)
	return resp, nil
}

// result es el subconjunto de `claude -p --output-format json` que usamos.
type result struct {
	Type      string `json:"type"`
	Subtype   string `json:"subtype"`
	IsError   bool   `json:"is_error"`
	Result    string `json:"result"`
	SessionID string `json:"session_id"`
	Usage     struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
	ModelUsage map[string]json.RawMessage `json:"modelUsage"`
}

// Parse convierte la salida JSON de Claude Code en una Response.
func Parse(out []byte) (*provider.Response, error) {
	var r result
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("claude: JSON inesperado: %w", err)
	}
	if r.IsError || (r.Subtype != "" && r.Subtype != "success") {
		msg := r.Result
		if isQuotaMessage(msg) {
			return nil, fmt.Errorf("claude: %w: %s", provider.ErrQuota, msg)
		}
		return nil, fmt.Errorf("claude: error (%s): %s", r.Subtype, msg)
	}
	model := ""
	for m := range r.ModelUsage { // el modelo principal suele ser el único
		model = m
		break
	}
	return &provider.Response{
		Provider:  "claude",
		Model:     model,
		Text:      r.Result,
		SessionID: r.SessionID,
		Usage: provider.Usage{
			InputTokens:      r.Usage.InputTokens,
			OutputTokens:     r.Usage.OutputTokens,
			CacheReadTokens:  r.Usage.CacheReadInputTokens,
			CacheWriteTokens: r.Usage.CacheCreationInputTokens,
		},
	}, nil
}

func isQuotaMessage(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "usage limit") || strings.Contains(s, "rate limit") || strings.Contains(s, "limit reached")
}

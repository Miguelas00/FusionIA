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
	// Se usa siempre stream-json porque es lo único que trae la cuota
	// restante (rate_limit_event). Los trozos de texto simplemente se ignoran.
	return c.RunStream(ctx, req, func(provider.Event) {})
}

// RunStream es Run pero avisando de cada trozo de respuesta según llega.
func (c *Claude) RunStream(ctx context.Context, req provider.Request, onEvent func(provider.Event)) (*provider.Response, error) {
	if err := c.Available(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := withTimeout(ctx, req.Timeout)
	defer cancel()
	start := time.Now()
	var final *provider.Response
	var limits *provider.Limits
	var parseErr error
	err := provider.ExecLines(ctx, req.WorkDir, req.Prompt, func(line []byte) {
		if l := ParseLimits(line); l != nil {
			limits = l
			return
		}
		ev, resp, err := ParseStreamLine(line)
		switch {
		case err != nil:
			parseErr = err
		case resp != nil:
			final = resp
		case ev != nil:
			onEvent(*ev)
		}
	}, bin, append(args(req, "stream-json"), "--verbose", "--include-partial-messages")...)
	if err != nil {
		return nil, err
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if final == nil {
		return nil, fmt.Errorf("claude: la respuesta terminó sin resultado")
	}
	final.Duration = time.Since(start)
	final.Limits = limits
	return final, nil
}

// ParseLimits lee un rate_limit_event de stream-json (nil si la línea es otra cosa).
func ParseLimits(line []byte) *provider.Limits {
	var ev struct {
		Type string `json:"type"`
		Info struct {
			IsUsingOverage bool `json:"isUsingOverage"`
			OverageEnabled bool `json:"overageEnabled"`
			Windows        map[string]struct {
				Utilization float64 `json:"utilization"`
				ResetsAt    int64   `json:"resetsAt"`
			} `json:"unifiedWindows"`
		} `json:"rate_limit_info"`
	}
	if err := json.Unmarshal(line, &ev); err != nil || ev.Type != "rate_limit_event" {
		return nil
	}
	l := &provider.Limits{UsingOverage: ev.Info.IsUsingOverage, OverageEnabled: ev.Info.OverageEnabled, Time: time.Now()}
	for _, name := range []string{"five_hour", "seven_day"} {
		if w, ok := ev.Info.Windows[name]; ok {
			l.Windows = append(l.Windows, provider.Window{Name: name, Utilization: w.Utilization, ResetsAt: time.Unix(w.ResetsAt, 0)})
		}
	}
	return l
}

func args(req provider.Request, format string) []string {
	a := []string{"-p", "--output-format", format}
	if req.Model != "" {
		a = append(a, "--model", req.Model)
	}
	if req.SessionID != "" {
		a = append(a, "--resume", req.SessionID)
	}
	if req.ReadOnly {
		a = append(a, "--permission-mode", "plan")
	}
	if req.AllowEdits && !req.ReadOnly {
		a = append(a, "--permission-mode", "acceptEdits")
	}
	if req.JSONSchema != "" {
		a = append(a, "--json-schema", req.JSONSchema)
	}
	if req.Light {
		// Sin herramientas ni MCP. OJO: NUNCA usar --bare, que ignora la sesión
		// de suscripción y exige ANTHROPIC_API_KEY (de pago). Regla nº 1.
		a = append(a, "--tools", "", "--strict-mcp-config")
	}
	for _, d := range req.AddDirs {
		a = append(a, "--add-dir", d)
	}
	return a
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d > 0 {
		return context.WithTimeout(ctx, d)
	}
	return context.WithCancel(ctx)
}

// ParseStreamLine interpreta una línea de `--output-format stream-json`:
// devuelve un evento (texto o actividad), la respuesta final, o nada.
func ParseStreamLine(line []byte) (*provider.Event, *provider.Response, error) {
	var head struct {
		Type  string `json:"type"`
		Event struct {
			Type  string `json:"type"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
			ContentBlock struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"content_block"`
		} `json:"event"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return nil, nil, nil // línea que no es JSON: se ignora
	}
	switch head.Type {
	case "stream_event":
		e := head.Event
		if e.Type == "content_block_delta" && e.Delta.Type == "text_delta" && e.Delta.Text != "" {
			return &provider.Event{Text: e.Delta.Text}, nil, nil
		}
		if e.Type == "content_block_start" && e.ContentBlock.Type == "tool_use" {
			return &provider.Event{Activity: toolLabel(e.ContentBlock.Name)}, nil, nil
		}
		if e.Type == "content_block_start" && e.ContentBlock.Type == "thinking" {
			return &provider.Event{Activity: "pensando"}, nil, nil
		}
	case "result":
		resp, err := Parse(line)
		return nil, resp, err
	}
	return nil, nil, nil
}

// toolLabel traduce las herramientas de Claude Code a algo legible.
func toolLabel(name string) string {
	switch name {
	case "Read":
		return "leyendo archivos"
	case "Grep", "Glob":
		return "buscando en archivos"
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		return "editando archivos"
	case "Bash":
		return "ejecutando comandos"
	case "WebFetch", "WebSearch":
		return "buscando en internet"
	case "Task", "Agent":
		return "lanzando un subagente"
	case "TodoWrite":
		return "organizando tareas"
	}
	return "usando " + name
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
	ModelUsage       map[string]json.RawMessage `json:"modelUsage"`
	StructuredOutput json.RawMessage            `json:"structured_output"` // con --json-schema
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
	text := r.Result
	if len(r.StructuredOutput) > 0 && string(r.StructuredOutput) != "null" {
		text = string(r.StructuredOutput)
	}
	return &provider.Response{
		Provider:  "claude",
		Model:     model,
		Text:      text,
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

// ArgsForTest expone los argumentos para los tests.
func ArgsForTest(req provider.Request, format string) []string { return args(req, format) }

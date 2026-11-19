package provider_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/provider/agy"
	"github.com/Miguelas00/FusionIA/internal/provider/claude"
)

// Fixtures recortados de salidas reales (2026-11-19).

func TestClaudeParse(t *testing.T) {
	out := []byte(`{"type":"result","subtype":"success","is_error":false,"result":"OK",
		"session_id":"abc","usage":{"input_tokens":2,"output_tokens":4,
		"cache_read_input_tokens":9449,"cache_creation_input_tokens":10653},
		"modelUsage":{"claude-opus-5-5":{"inputTokens":2}}}`)
	r, err := claude.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "OK" || r.SessionID != "abc" || r.Model != "claude-opus-5-5" {
		t.Fatalf("respuesta inesperada: %+v", r)
	}
	if r.Usage.Total() != 2+4+9449+10653 {
		t.Fatalf("usage total = %d", r.Usage.Total())
	}
}

func TestClaudeParseQuota(t *testing.T) {
	out := []byte(`{"type":"result","subtype":"error","is_error":true,"result":"Claude usage limit reached"}`)
	_, err := claude.Parse(out)
	if !errors.Is(err, provider.ErrQuota) {
		t.Fatalf("esperaba ErrQuota, obtuve %v", err)
	}
}

func TestAgyParse(t *testing.T) {
	out := []byte(`{"conversation_id":"cbd3","status":"SUCCESS","response":"OK\n",
		"duration_seconds":3.2,"num_turns":1,"usage":{"input_tokens":10086,
		"output_tokens":1,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":10087}}`)
	r, err := agy.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "OK" || r.SessionID != "cbd3" || r.Usage.Total() != 10087 {
		t.Fatalf("respuesta inesperada: %+v", r)
	}
}

func TestAgyParseModels(t *testing.T) {
	out := []byte("Fetching available models...\ngemini-3.8-flash-low\tGemini 3.8 Flash (Low)\nclaude-sonnet-4-6\tClaude Sonnet 4.6 (Thinking)\n")
	m := agy.ParseModels(out)
	if len(m) != 2 || m[0].ID != "gemini-3.8-flash-low" || m[1].Name != "Claude Sonnet 4.6 (Thinking)" {
		t.Fatalf("modelos inesperados: %+v", m)
	}
}

func TestIsAuthMessage(t *testing.T) {
	if !provider.IsAuthMessage("Authentication required. Please visit the URL to log in") {
		t.Error("debería detectar el mensaje de agy")
	}
	if provider.IsAuthMessage("rate limit exceeded") {
		t.Error("no es un mensaje de sesión")
	}
}

func TestClaudeAuthStatus(t *testing.T) {
	ok := []byte(`{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","subscriptionType":"pro"}`)
	if err := claude.ParseAuthStatus(ok); err != nil {
		t.Fatalf("suscripción válida rechazada: %v", err)
	}
	for _, bad := range []string{
		`{"loggedIn":true,"authMethod":"api_key","apiProvider":"firstParty"}`,
		`{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"bedrock","subscriptionType":"pro"}`,
		`{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty"}`,
	} {
		if err := claude.ParseAuthStatus([]byte(bad)); !errors.Is(err, provider.ErrPaidAPI) {
			t.Errorf("debería bloquear %s; obtuve %v", bad, err)
		}
	}
	if err := claude.ParseAuthStatus([]byte(`{"loggedIn":false}`)); !errors.Is(err, provider.ErrAuth) {
		t.Errorf("sin sesión debería ser ErrAuth: %v", err)
	}
}

func TestClaudeStream(t *testing.T) {
	lines := []string{
		`{"type":"system","subtype":"init"}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"text","text":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"1, 2"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use","name":"Read"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":", 3"}}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"1, 2, 3","session_id":"s1","usage":{"input_tokens":5}}`,
	}
	var text, acts string
	var final *provider.Response
	for _, l := range lines {
		ev, resp, err := claude.ParseStreamLine([]byte(l))
		if err != nil {
			t.Fatal(err)
		}
		if ev != nil {
			text += ev.Text
			acts += ev.Activity
		}
		if resp != nil {
			final = resp
		}
	}
	if text != "1, 2, 3" || acts != "leyendo archivos" || final == nil || final.SessionID != "s1" {
		t.Fatalf("stream mal interpretado: %q %q %+v", text, acts, final)
	}
}

func TestAgyStream(t *testing.T) {
	lines := []string{
		`{"event":"init","conversation_id":"c1"}`,
		`{"event":"step_update","step_update":{"step_index":0,"state":"DONE","step_type":"user_input"}}`,
		`{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"view_file"}}`,
		`{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"1, 2"}}`,
		`{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"agent_response","text_delta":", 3\n"}}`,
		`{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","response":"1, 2, 3\n","usage":{"input_tokens":10,"output_tokens":3}}}`,
	}
	var text, acts string
	var final *provider.Response
	for _, l := range lines {
		ev, resp, err := agy.ParseStreamLine([]byte(l))
		if err != nil {
			t.Fatal(err)
		}
		if ev != nil {
			text += ev.Text
			acts += ev.Activity
		}
		if resp != nil {
			final = resp
		}
	}
	if text != "1, 2, 3\n" || acts != "leyendo archivos" || final == nil || final.Text != "1, 2, 3" || final.SessionID != "c1" {
		t.Fatalf("stream mal interpretado: %q %q %+v", text, acts, final)
	}
}

func TestClaudeArgsNeverBare(t *testing.T) {
	for _, light := range []bool{false, true} {
		a := claude.ArgsForTest(provider.Request{Light: light, Model: "opus"}, "json")
		joined := strings.Join(a, " ")
		if strings.Contains(joined, "--bare") {
			t.Fatal("--bare usa ANTHROPIC_API_KEY (de pago): prohibido")
		}
		if light != strings.Contains(joined, "--strict-mcp-config") {
			t.Errorf("modo ligero mal aplicado (light=%v): %s", light, joined)
		}
	}
}

func TestClaudeLimits(t *testing.T) {
	line := []byte(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","isUsingOverage":false,"overageEnabled":false,"unifiedWindows":{"five_hour":{"utilization":0.14,"resetsAt":1795131600,"status":"allowed"},"seven_day":{"utilization":0.29,"resetsAt":1795665600,"status":"allowed"}}}}`)
	l := claude.ParseLimits(line)
	if l == nil || len(l.Windows) != 2 || l.Windows[0].Name != "five_hour" || l.Windows[0].Utilization != 0.14 || l.Windows[1].ResetsAt.Unix() != 1795665600 {
		t.Fatalf("límites mal leídos: %+v", l)
	}
	if claude.ParseLimits([]byte(`{"type":"result"}`)) != nil {
		t.Error("otra línea no son límites")
	}
}

func TestAgyDeniedActionsKeepsEdits(t *testing.T) {
	out := []byte(`{"conversation_id":"x","status":"SUCCESS","response":"","usage":{"input_tokens":5,"output_tokens":1},"denied_actions":[{"action":"command","display_name":"Bash"}]}`)
	r, err := agy.Parse(out)
	if err != nil || !strings.Contains(r.Text, "Bash") {
		t.Fatalf("debe devolver un aviso, no fallar: %v %+v", err, r)
	}
}

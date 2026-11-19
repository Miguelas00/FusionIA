package provider_test

import (
	"errors"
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

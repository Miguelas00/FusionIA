package provider

import (
	"slices"
	"testing"
)

func TestFilterEnvBlocksPaidAPIs(t *testing.T) {
	in := []string{
		"HOME=/home/x",
		"PATH=/usr/bin",
		"ANTHROPIC_API_KEY=sk-ant-xxx",
		"GEMINI_API_KEY=abc",
		"GOOGLE_API_KEY=abc",
		"CLAUDE_CODE_USE_BEDROCK=1",
		"MISTRAL_API_KEY=x", // cualquier *_API_KEY
		"openai_api_key=x",  // da igual mayúsculas/minúsculas
	}
	got := filterEnv(in)
	want := []string{"HOME=/home/x", "PATH=/usr/bin"}
	if !slices.Equal(got, want) {
		t.Fatalf("filterEnv = %v; quiero %v", got, want)
	}
}

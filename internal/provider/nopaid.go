package provider

// REGLA Nº 1 DE BATUTA: NUNCA USAR APIs DE PAGO.
//
// Batuta solo usa las suscripciones que el usuario ya tiene, a través de las
// CLIs oficiales con sesión iniciada. Algunas CLIs, si encuentran una clave
// de API en el entorno, la usan EN LUGAR de la suscripción y cobran por
// token sin avisar (p.ej. `claude` con ANTHROPIC_API_KEY, `agy` con
// GEMINI_API_KEY). Para que eso sea imposible:
//
//  1. SafeEnv: a cada CLI se le pasa el entorno SIN ninguna variable de
//     claves de API, tokens o proveedores de pago (Bedrock, Vertex...).
//  2. Cada adaptador verifica, cuando puede, que la sesión es de
//     suscripción (ver claude.checkSubscription) y si no, se niega a usarla.
//
// No añadir nunca código que use claves de API ni SDKs de pago.

import (
	"errors"
	"os"
	"strings"
)

// ErrPaidAPI: la CLI usaría una API de pago en vez de la suscripción.
var ErrPaidAPI = errors.New("BLOQUEADO: usaría una API de pago en lugar de tu suscripción")

// blockedEnv: variables que harían que una CLI use API de pago.
var blockedEnv = map[string]bool{
	// Anthropic / Claude Code
	"ANTHROPIC_API_KEY":           true,
	"ANTHROPIC_AUTH_TOKEN":        true,
	"ANTHROPIC_BASE_URL":          true,
	"CLAUDE_CODE_USE_BEDROCK":     true,
	"CLAUDE_CODE_USE_VERTEX":      true,
	"CLAUDE_CODE_USE_FOUNDRY":     true,
	"AWS_BEARER_TOKEN_BEDROCK":    true,
	"ANTHROPIC_VERTEX_PROJECT_ID": true,
	// Google / Gemini / Antigravity
	"GEMINI_API_KEY":                 true,
	"GOOGLE_API_KEY":                 true,
	"GOOGLE_GENAI_USE_VERTEXAI":      true,
	"GOOGLE_APPLICATION_CREDENTIALS": true,
	// OpenAI / otros (por si se añaden CLIs en el futuro)
	"OPENAI_API_KEY":       true,
	"OPENAI_BASE_URL":      true,
	"AZURE_OPENAI_API_KEY": true,
}

// isBlockedEnv decide si una variable de entorno no debe llegar a las CLIs.
func isBlockedEnv(name string) bool {
	up := strings.ToUpper(name)
	return blockedEnv[up] || strings.HasSuffix(up, "_API_KEY")
}

// SafeEnv devuelve el entorno actual sin variables de APIs de pago.
func SafeEnv() []string {
	return filterEnv(os.Environ())
}

func filterEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !isBlockedEnv(name) {
			out = append(out, kv)
		}
	}
	return out
}

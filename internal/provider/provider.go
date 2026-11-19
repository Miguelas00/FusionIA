// Package provider define la interfaz común que debe cumplir cada IA
// (Claude Code, Antigravity, Gemini CLI, Codex, Ollama...).
//
// Añadir una IA nueva = crear un subpaquete que implemente Provider.
// El resto del programa (router, orquestador, TUI) no debe conocer
// los detalles de cada CLI.
package provider

import (
	"context"
	"errors"
	"time"
)

// Request es una tarea concreta que se le pide a una IA.
type Request struct {
	Prompt    string   // texto de la tarea
	Model     string   // modelo concreto; vacío = el por defecto de la CLI
	WorkDir   string   // directorio de trabajo; vacío = el actual
	AddDirs   []string // directorios extra que la IA puede leer (archivos adjuntos)
	SessionID string   // reanudar conversación previa (ahorra tokens de contexto)
	ReadOnly  bool     // modo plan / solo lectura: la IA no debe editar archivos
	// AllowEdits deja que la IA edite archivos sin preguntar. Solo en pasos que
	// el usuario ha aprobado explícitamente (p.ej. "implementar" de un flujo).
	AllowEdits bool
	JSONSchema string // si no está vacío, la respuesta debe cumplir este esquema JSON
	// Light: modo ligero para tareas que son solo texto (traducir, redactar a
	// partir de lo que va en el prompt…): sin herramientas ni servidores MCP.
	// En Claude baja el coste fijo por llamada de ~20-34k a ~4k tokens.
	Light bool
	// Cacheable: se puede reutilizar una respuesta idéntica (pasos de planes).
	Cacheable bool
	Files     []string      // adjuntos (solo para la clave de caché; la IA los lee del disco)
	Timeout   time.Duration // 0 = sin límite propio (se respeta el ctx)
}

// Usage es el consumo de tokens normalizado entre proveedores.
type Usage struct {
	InputTokens      int `json:"input_tokens"`
	OutputTokens     int `json:"output_tokens"`
	CacheReadTokens  int `json:"cache_read_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens"`
	ThinkingTokens   int `json:"thinking_tokens"`
}

// Total devuelve todos los tokens procesados en la llamada.
func (u Usage) Total() int {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens + u.ThinkingTokens
}

// Response es la respuesta normalizada de cualquier proveedor.
type Response struct {
	Provider  string        `json:"provider"`
	Model     string        `json:"model,omitempty"`
	Text      string        `json:"text"`
	SessionID string        `json:"session_id,omitempty"`
	Usage     Usage         `json:"usage"`
	Duration  time.Duration `json:"duration"`
	Limits    *Limits       `json:"limits,omitempty"` // cuota informada por la CLI (si la da)
}

// Model describe un modelo que ofrece un proveedor.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Provider es lo que cada adaptador de IA debe implementar.
type Provider interface {
	// Name es el identificador corto: "claude", "agy", ...
	Name() string
	// Available comprueba que la CLI está instalada.
	Available(ctx context.Context) error
	// Models lista los modelos disponibles con la suscripción del usuario.
	Models(ctx context.Context) ([]Model, error)
	// Run ejecuta una tarea y devuelve la respuesta normalizada.
	Run(ctx context.Context, req Request) (*Response, error)
}

// Event es algo que pasa mientras una IA trabaja (respuestas en vivo).
type Event struct {
	Text     string // trozo nuevo de la respuesta
	Activity string // qué está haciendo: "leyendo archivo", "usando Bash"...
}

// Window es una ventana de límite de uso de la suscripción.
type Window struct {
	Name        string    `json:"name"`        // "five_hour", "seven_day"
	Utilization float64   `json:"utilization"` // 0..1
	ResetsAt    time.Time `json:"resets_at"`
}

// Limits es lo que la CLI informa sobre la cuota de la suscripción.
type Limits struct {
	Windows        []Window  `json:"windows"`
	UsingOverage   bool      `json:"using_overage"`   // ⛔ está cobrando uso extra
	OverageEnabled bool      `json:"overage_enabled"` // la cuenta permite uso extra de pago
	Time           time.Time `json:"time"`
}

// Streamer lo implementan los proveedores que pueden dar la respuesta en vivo.
type Streamer interface {
	RunStream(ctx context.Context, req Request, onEvent func(Event)) (*Response, error)
}

// Errores comunes que el router usa para decidir alternativas.
var (
	ErrNotInstalled = errors.New("CLI no instalada o no encontrada en PATH")
	ErrQuota        = errors.New("cuota o límite de uso alcanzado")
	ErrAuth         = errors.New("sesión no iniciada o caducada")
)

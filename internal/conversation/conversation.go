// Package conversation guarda las conversaciones de Batuta para que las IAs
// recuerden lo hablado, igual que en Claude Code o agy.
//
// Cómo se ahorra:
//   - Cada IA (proveedor) continúa SU propia sesión (--resume / --conversation):
//     no hay que reenviarle lo que ya vio.
//   - Si a mitad de conversación entra otra IA, solo se le pasa lo que se
//     perdió, recortado (ContextFor).
//
// Se guardan en <estado>/conversations/<id>.json con permisos 0600 (pueden
// contener información privada).
package conversation

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Turn es un mensaje de la conversación.
type Turn struct {
	Role   string    `json:"role"` // "user" | "assistant"
	Text   string    `json:"text"`
	Target string    `json:"target,omitempty"` // qué IA respondió
	Time   time.Time `json:"time"`
	Tokens int       `json:"tokens,omitempty"`
}

// Session es la sesión propia de una IA dentro de la conversación.
type Session struct {
	ID   string `json:"id"`
	Seen int    `json:"seen"` // cuántos turnos de la conversación conoce ya
}

// Conversation es una conversación completa.
type Conversation struct {
	ID       string             `json:"id"`
	Title    string             `json:"title"`
	WorkDir  string             `json:"workdir"`
	Created  time.Time          `json:"created"`
	Updated  time.Time          `json:"updated"`
	Turns    []Turn             `json:"turns"`
	Sessions map[string]Session `json:"sessions"` // por proveedor: "claude", "agy"
}

// New crea una conversación vacía.
func New(workDir string) *Conversation {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	now := time.Now()
	return &Conversation{
		ID:       now.Format("20060102-150405") + "-" + hex.EncodeToString(b),
		WorkDir:  workDir,
		Created:  now,
		Updated:  now,
		Sessions: map[string]Session{},
	}
}

// Empty indica si aún no hay mensajes.
func (c *Conversation) Empty() bool { return len(c.Turns) == 0 }

// LastTarget devuelve la última IA que respondió ("" si ninguna).
func (c *Conversation) LastTarget() string {
	for i := len(c.Turns) - 1; i >= 0; i-- {
		if c.Turns[i].Role == "assistant" {
			return c.Turns[i].Target
		}
	}
	return ""
}

// SessionFor devuelve el ID de sesión de un proveedor ("" si no tiene).
func (c *Conversation) SessionFor(provider string) string {
	return c.Sessions[provider].ID
}

// Límites del contexto que se pasa a una IA que se incorpora a mitad.
const (
	maxContextChars = 16000 // ~4k tokens
	maxTurnChars    = 2500
)

// ContextFor devuelve los mensajes que `provider` aún no ha visto, como
// texto para anteponer al prompt. "" si no se ha perdido nada.
func (c *Conversation) ContextFor(provider string) string {
	seen := c.Sessions[provider].Seen
	if seen >= len(c.Turns) {
		return ""
	}
	missed := c.Turns[seen:]
	// Desde el final hacia atrás, hasta llenar el presupuesto.
	var parts []string
	total, omitted := 0, 0
	for i := len(missed) - 1; i >= 0; i-- {
		line := formatTurn(missed[i])
		if total+len(line) > maxContextChars {
			omitted = i + 1
			break
		}
		parts = append([]string{line}, parts...)
		total += len(line)
	}
	var b strings.Builder
	b.WriteString("[Contexto: mensajes anteriores de esta conversación que no has visto (los respondieron otras IAs). Úsalos como contexto; no los repitas.]\n")
	if omitted > 0 {
		fmt.Fprintf(&b, "(%d mensajes más antiguos omitidos)\n", omitted)
	}
	b.WriteString(strings.Join(parts, "\n"))
	b.WriteString("\n[Fin del contexto]\n\n")
	return b.String()
}

func formatTurn(t Turn) string {
	text := t.Text
	if len(text) > maxTurnChars {
		cut := maxTurnChars
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut] + " …(recortado)"
	}
	if t.Role == "user" {
		return "Usuario: " + text
	}
	return fmt.Sprintf("Asistente (%s): %s", t.Target, text)
}

// AddExchange registra una pregunta y su respuesta, y anota que la IA
// `provider` (con su sesión) ya conoce toda la conversación.
func (c *Conversation) AddExchange(user, answer, target, provider, sessionID string, tokens int) {
	now := time.Now()
	if c.Title == "" {
		c.Title = title(user)
	}
	c.Turns = append(c.Turns,
		Turn{Role: "user", Text: user, Time: now},
		Turn{Role: "assistant", Text: answer, Target: target, Time: now, Tokens: tokens},
	)
	if sessionID != "" {
		c.Sessions[provider] = Session{ID: sessionID, Seen: len(c.Turns)}
	}
	c.Updated = now
}

func title(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 60 {
		r := []rune(s)
		s = string(r[:60]) + "…"
	}
	return s
}

// --- almacén ---

// Store guarda conversaciones en una carpeta.
type Store struct{ dir string }

// OpenStore abre (y crea) la carpeta de conversaciones.
func OpenStore(stateDir string) (*Store, error) {
	dir := filepath.Join(stateDir, "conversations")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

// Save guarda la conversación (escritura atómica). Las vacías no se guardan.
func (s *Store) Save(c *Conversation) error {
	if c.Empty() {
		return nil
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path(c.ID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path(c.ID))
}

// Load carga una conversación por ID.
func (s *Store) Load(id string) (*Conversation, error) {
	if strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return nil, fmt.Errorf("id de conversación no válido")
	}
	b, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, err
	}
	var c Conversation
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.Sessions == nil {
		c.Sessions = map[string]Session{}
	}
	return &c, nil
}

// Summary es lo que se muestra en la lista de /reanudar.
type Summary struct {
	ID      string
	Title   string
	WorkDir string
	Updated time.Time
	Turns   int
}

// List devuelve las conversaciones más recientes primero. Si workDir no está
// vacío, solo las de esa carpeta.
func (s *Store) List(workDir string, limit int) ([]Summary, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []Summary
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		c, err := s.Load(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil || (workDir != "" && c.WorkDir != workDir) {
			continue
		}
		out = append(out, Summary{c.ID, c.Title, c.WorkDir, c.Updated, len(c.Turns)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

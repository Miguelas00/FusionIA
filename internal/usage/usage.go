// Package usage guarda el registro de uso (tokens por llamada) y el estado
// de cuota de cada destino. Se guarda en un directorio de estado global
// (no por proyecto), porque las cuotas son de la cuenta del usuario:
//
//	$BATUTA_STATE_DIR  o  $XDG_STATE_HOME/batuta  o  ~/.local/state/batuta
package usage

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
)

// accountWide: proveedores cuya cuota es de toda la cuenta (si se agota,
// se agotan todos sus modelos). En el resto, la cuota se mira por modelo.
var accountWide = map[string]bool{"claude": true}

// QuotaKey es la clave con la que se guarda el estado de cuota de un destino.
func QuotaKey(t config.Target) string {
	if accountWide[t.Provider] || t.Model == "" {
		return t.Provider
	}
	return t.String()
}

// Entry es una línea del registro de uso.
type Entry struct {
	Time       time.Time `json:"time"`
	Target     string    `json:"target"`
	Model      string    `json:"model,omitempty"` // modelo real que respondió
	Kind       string    `json:"kind,omitempty"`
	Rule       string    `json:"rule,omitempty"`
	OK         bool      `json:"ok"`
	Error      string    `json:"error,omitempty"`
	Tokens     int       `json:"tokens"`
	DurationMS int64     `json:"duration_ms"`
	Light      bool      `json:"light,omitempty"`  // modo ligero (sin herramientas)
	Cached     bool      `json:"cached,omitempty"` // reutilizada de la caché (0 tokens)
}

// Store gestiona usage.jsonl, quota.json y limits.json.
type Store struct {
	dir string
	now func() time.Time
	mu  sync.Mutex
	// StopAt: a partir de esta utilización (0..1) de cualquier ventana, el
	// proveedor se considera sin cuota hasta que se renueve. 0 = 0.95.
	StopAt float64
}

// DefaultDir devuelve el directorio de estado.
func DefaultDir() string {
	if d := os.Getenv("BATUTA_STATE_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "batuta")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "batuta-state")
	}
	return filepath.Join(home, ".local", "state", "batuta")
}

// Open abre (y crea si hace falta) el almacén en dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir, now: time.Now}, nil
}

// Dir devuelve la carpeta del almacén.
func (s *Store) Dir() string { return s.dir }

// Record añade una entrada al registro de uso.
func (s *Store) Record(e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Time.IsZero() {
		e.Time = s.now()
	}
	f, err := os.OpenFile(filepath.Join(s.dir, "usage.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	_, err = f.Write(append(b, '\n'))
	return err
}

// --- Cuotas ---

func (s *Store) quotaPath() string { return filepath.Join(s.dir, "quota.json") }

func (s *Store) loadQuota() (map[string]time.Time, error) {
	m := map[string]time.Time{}
	b, err := os.ReadFile(s.quotaPath())
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &m); err != nil {
			return map[string]time.Time{}, nil // archivo corrupto: empezar de cero
		}
	}
	return m, nil
}

func (s *Store) saveQuota(m map[string]time.Time) error {
	b, _ := json.MarshalIndent(m, "", "  ")
	tmp := s.quotaPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.quotaPath()) // escritura atómica
}

// MarkExhausted marca un destino sin cuota durante `cooldown`.
func (s *Store) MarkExhausted(t config.Target, cooldown time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.loadQuota()
	if err != nil {
		return err
	}
	m[QuotaKey(t)] = s.now().Add(cooldown)
	return s.saveQuota(m)
}

// ExhaustedUntil indica si el destino está sin cuota y hasta cuándo: por un
// error de cuota reciente, o porque la CLI informó de que se está acabando.
func (s *Store) ExhaustedUntil(t config.Target) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, err := s.loadQuota(); err == nil {
		if until, ok := m[QuotaKey(t)]; ok && s.now().Before(until) {
			return until, true
		}
	}
	if all, err := s.loadLimits(); err == nil {
		if l, ok := all[t.Provider]; ok {
			stop := s.StopAt
			if stop <= 0 {
				stop = 0.95
			}
			var until time.Time
			for _, w := range l.Windows {
				if w.Utilization >= stop && s.now().Before(w.ResetsAt) && w.ResetsAt.After(until) {
					until = w.ResetsAt
				}
			}
			if !until.IsZero() {
				return until, true
			}
		}
	}
	return time.Time{}, false
}

// --- límites informados por las CLIs (cuánta cuota queda) ---

func (s *Store) limitsPath() string { return filepath.Join(s.dir, "limits.json") }

func (s *Store) loadLimits() (map[string]provider.Limits, error) {
	m := map[string]provider.Limits{}
	b, err := os.ReadFile(s.limitsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(b, &m) != nil {
		return map[string]provider.Limits{}, nil
	}
	return m, nil
}

// SaveLimits guarda la última cuota informada por un proveedor.
func (s *Store) SaveLimits(prov string, l provider.Limits) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.loadLimits()
	if err != nil {
		return err
	}
	m[prov] = l
	b, _ := json.MarshalIndent(m, "", "  ")
	tmp := s.limitsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.limitsPath())
}

// Limits devuelve la última cuota conocida de un proveedor.
func (s *Store) Limits(prov string) (provider.Limits, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.loadLimits()
	if err != nil {
		return provider.Limits{}, false
	}
	l, ok := m[prov]
	return l, ok
}

// QuotaStatus devuelve los destinos actualmente sin cuota (ordenados).
type QuotaStatus struct {
	Key   string
	Until time.Time
}

func (s *Store) Exhausted() ([]QuotaStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.loadQuota()
	if err != nil {
		return nil, err
	}
	var out []QuotaStatus
	for k, until := range m {
		if s.now().Before(until) {
			out = append(out, QuotaStatus{k, until})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// ResetQuota borra el estado de cuota (todo si key == "").
func (s *Store) ResetQuota(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key == "" {
		return s.saveQuota(map[string]time.Time{})
	}
	m, err := s.loadQuota()
	if err != nil {
		return err
	}
	delete(m, key)
	return s.saveQuota(m)
}

// WindowLabel: "5 h", "semana".
func WindowLabel(name string) string {
	switch name {
	case "five_hour":
		return "5 h"
	case "seven_day":
		return "semana"
	}
	return name
}

// ResetLabel: "a las 18:00", "el jue a las 21:00".
func ResetLabel(t, now time.Time) string {
	t = t.Local()
	if t.YearDay() == now.Local().YearDay() && t.Year() == now.Year() {
		return "a las " + t.Format("15:04")
	}
	dias := []string{"dom", "lun", "mar", "mié", "jue", "vie", "sáb"}
	return "el " + dias[t.Weekday()] + " a las " + t.Format("15:04")
}

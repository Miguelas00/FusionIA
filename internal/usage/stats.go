package usage

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Coste fijo aproximado de una llamada a Claude SIN modo ligero (medido:
// 20-34k según la carpeta). Se usa para estimar lo ahorrado por el modo ligero
// cuando aún no hay historial suficiente.
const claudeBaseline = 25000

// Agg acumula llamadas y tokens.
type Agg struct {
	Calls  int
	Tokens int
	Light  int // llamadas en modo ligero
	Cached int // reutilizadas de la caché
	Failed int
}

func (a *Agg) add(e Entry) {
	if !e.OK {
		a.Failed++
		return
	}
	a.Calls++
	a.Tokens += e.Tokens
	if e.Light {
		a.Light++
	}
	if e.Cached {
		a.Cached++
	}
}

// Stats es el resumen del uso en un periodo.
type Stats struct {
	Since      time.Time
	Total      Agg
	ByProvider map[string]*Agg
	ByTarget   map[string]*Agg
	ByKind     map[string]*Agg
	ByDay      map[string]map[string]int // "2026-11-19" → proveedor → tokens
	// LightSaved: tokens de Claude que se estima que se ahorraron con el modo ligero.
	LightSaved int
}

// Entries lee el registro de uso desde `since`.
func (s *Store) Entries(since time.Time) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.Open(filepath.Join(s.dir, "usage.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Time.Before(since) {
			continue
		}
		out = append(out, e)
	}
	return out, sc.Err()
}

// Summarize agrupa las entradas.
func Summarize(entries []Entry, since time.Time) Stats {
	st := Stats{Since: since, ByProvider: map[string]*Agg{}, ByTarget: map[string]*Agg{},
		ByKind: map[string]*Agg{}, ByDay: map[string]map[string]int{}}
	get := func(m map[string]*Agg, k string) *Agg {
		if m[k] == nil {
			m[k] = &Agg{}
		}
		return m[k]
	}
	// Coste medio real de Claude sin modo ligero, para estimar el ahorro.
	var heavy, heavyN int
	for _, e := range entries {
		if e.OK && !e.Light && providerOf(e.Target) == "claude" {
			heavy += e.Tokens
			heavyN++
		}
	}
	baseline := claudeBaseline
	if heavyN >= 3 {
		baseline = heavy / heavyN
	}
	for _, e := range entries {
		prov := providerOf(e.Target)
		st.Total.add(e)
		get(st.ByProvider, prov).add(e)
		get(st.ByTarget, e.Target).add(e)
		if e.Kind != "" {
			get(st.ByKind, e.Kind).add(e)
		}
		if e.OK {
			day := e.Time.Local().Format("2006-01-02")
			if st.ByDay[day] == nil {
				st.ByDay[day] = map[string]int{}
			}
			st.ByDay[day][prov] += e.Tokens
			if e.Light && prov == "claude" && baseline > e.Tokens {
				st.LightSaved += baseline - e.Tokens
			}
		}
	}
	return st
}

// Days devuelve los días con uso, ordenados.
func (st Stats) Days() []string {
	var ds []string
	for d := range st.ByDay {
		ds = append(ds, d)
	}
	sort.Strings(ds)
	return ds
}

// Keys devuelve las claves de un mapa de Agg ordenadas por tokens (desc).
func Keys(m map[string]*Agg) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		if m[ks[i]].Tokens != m[ks[j]].Tokens {
			return m[ks[i]].Tokens > m[ks[j]].Tokens
		}
		return ks[i] < ks[j]
	})
	return ks
}

func providerOf(target string) string {
	p, _, _ := strings.Cut(target, ":")
	return p
}

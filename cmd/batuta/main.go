// batuta: orquestador de IAs por suscripción (Claude Code, Antigravity...).
//
//	batuta "prompt"                      el router elige la IA y lo ejecuta
//	batuta "@agy:gemini-3.8-flash-low …" forzar proveedor[:modelo]
//	batuta -f informe.pdf "resume esto"  adjuntar archivos (la IA los lee)
//	batuta route "prompt"                ver qué IA elegiría, sin gastar cuota
//	batuta providers                     CLIs instaladas y sus modelos
//	batuta quota [mark|reset …]          ver / marcar / borrar destinos sin cuota
//	batuta config [init]                 ver config efectiva / crear la global
//
// La TUI interactiva llega en la fase 2.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/provider/agy"
	"github.com/Miguelas00/FusionIA/internal/provider/claude"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/runner"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

// providerOrder: orden estable para listar proveedores.
var providerOrder = []string{"claude", "agy"}

func registry() map[string]provider.Provider {
	m := map[string]provider.Provider{"claude": claude.New(), "agy": agy.New()}
	// Para demos/pruebas: BATUTA_SIMULATE_QUOTA="claude,agy:gemini-3.8-flash-low"
	// hace que esos destinos respondan "sin cuota" sin llamar a la IA.
	if sim := os.Getenv("BATUTA_SIMULATE_QUOTA"); sim != "" {
		keys := strings.Split(sim, ",")
		for name, p := range m {
			m[name] = &simulatedQuota{Provider: p, keys: keys}
		}
	}
	return m
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var code int
	switch sub := firstArg(); sub {
	case "providers":
		code = cmdProviders(ctx)
	case "quota":
		code = cmdQuota(os.Args[2:])
	case "config":
		code = cmdConfig(os.Args[2:])
	case "route":
		code = cmdRun(ctx, os.Args[2:], true)
	case "help", "-h", "--help":
		usageText(os.Stdout)
	default:
		code = cmdRun(ctx, os.Args[1:], false)
	}
	os.Exit(code)
}

func firstArg() string {
	if len(os.Args) > 1 {
		return os.Args[1]
	}
	return ""
}

func usageText(w io.Writer) {
	fmt.Fprint(w, `batuta — dirige varias IAs usando tus suscripciones

Uso:
  batuta [opciones] "prompt"         el router elige la IA y lo ejecuta
  batuta "@claude:opus prompt"       forzar proveedor[:modelo]
  batuta route [opciones] "prompt"   ver qué IA elegiría (no gasta cuota)
  batuta providers                   CLIs instaladas y modelos disponibles
  batuta quota                       destinos marcados sin cuota
  batuta quota mark destino [5h]     avisar de que una IA está sin cuota
  batuta quota reset [clave]         borrar marca de cuota (todas o una)
  batuta config                      config efectiva y archivos cargados
  batuta config init                 crear ~/.config/batuta/config.yaml editable

Opciones:
  -f archivo      adjuntar archivo (repetible); la IA lo lee por su cuenta
  -provider X     forzar proveedor (claude | agy)
  -model M        forzar modelo (junto con -provider)
  -readonly       modo plan / solo lectura (la IA no edita archivos)
  -dry-run        solo mostrar la decisión, sin ejecutar
  -json           salida JSON (respuesta + decisión)
  -q              no mostrar la explicación del router
  -timeout D      tiempo máximo por intento (por defecto 10m)
`)
}

// --- comando principal ---

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func cmdRun(ctx context.Context, args []string, dryRun bool) int {
	fs := flag.NewFlagSet("batuta", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var files multiFlag
	fs.Var(&files, "f", "")
	promptFlag := fs.String("p", "", "")
	prov := fs.String("provider", "", "")
	model := fs.String("model", "", "")
	readonly := fs.Bool("readonly", false, "")
	asJSON := fs.Bool("json", false, "")
	quiet := fs.Bool("q", false, "")
	dry := fs.Bool("dry-run", false, "")
	timeout := fs.Duration("timeout", 10*time.Minute, "")

	// Permitir flags antes y después del prompt: batuta "x" -f a.txt
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			usageText(os.Stderr)
			return 2
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
	dryRun = dryRun || *dry

	prompt := strings.TrimSpace(strings.Join(append([]string{*promptFlag}, positional...), " "))
	if prompt == "" {
		fmt.Fprintln(os.Stderr, "Falta el prompt. (La TUI interactiva llegará en la fase 2.)")
		usageText(os.Stderr)
		return 2
	}

	// Destino forzado: @proveedor[:modelo] en el prompt o flags.
	forced, prompt := router.ParseOverride(prompt)
	if *prov != "" {
		forced = &config.Target{Provider: *prov, Model: *model}
	} else if *model != "" {
		fmt.Fprintln(os.Stderr, "error: -model necesita -provider (o usa @proveedor:modelo)")
		return 2
	}
	if prompt == "" {
		fmt.Fprintln(os.Stderr, "error: el prompt está vacío tras el @destino")
		return 2
	}

	// Archivos adjuntos: rutas absolutas, tamaño total y carpetas a permitir.
	var fileBytes int64
	var dirs, abs []string
	for _, f := range files {
		p, err := filepath.Abs(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 2
		}
		st, err := os.Stat(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error: no se puede leer el adjunto:", err)
			return 2
		}
		fileBytes += st.Size()
		abs = append(abs, p)
		if d := filepath.Dir(p); !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	fullPrompt := prompt
	if len(abs) > 0 {
		fullPrompt += "\n\nArchivos adjuntos (léelos tú directamente desde el disco):\n- " + strings.Join(abs, "\n- ")
	}

	providers := registry()
	cfg, store, err := loadAll(providers)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	r := &router.Router{Cfg: cfg, Quota: store, Installed: installed(ctx, providers)}
	d, err := r.Route(router.Input{Prompt: prompt, FileBytes: fileBytes, Forced: forced})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}

	if dryRun {
		if *asJSON {
			printJSON(map[string]any{"decision": decisionJSON(d)})
		} else {
			fmt.Println(d.Explain())
		}
		return 0
	}
	if !*quiet && !*asJSON {
		fmt.Fprintln(os.Stderr, dim(d.Explain()))
	}

	run := &runner.Runner{
		Providers: providers,
		Store:     store,
		Cooldown:  cfg.QuotaCooldown,
		OnFallback: func(from config.Target, err error) {
			if !*asJSON {
				why := "sin cuota"
				switch {
				case errors.Is(err, provider.ErrAuth):
					why = "sin sesión iniciada (abre `" + from.Provider + "` e inicia sesión)"
				case errors.Is(err, provider.ErrNotInstalled):
					why = "no instalado"
				case errors.Is(err, provider.ErrPaidAPI):
					why = "BLOQUEADO: no está usando tu suscripción (nunca se usan APIs de pago)"
				}
				fmt.Fprintln(os.Stderr, yellow(fmt.Sprintf("⚠ %s %s → pruebo el siguiente", from, why)))
			}
		},
	}
	wd, _ := os.Getwd()
	res, err := run.Run(ctx, d, provider.Request{
		Prompt: fullPrompt, WorkDir: wd, AddDirs: dirs, ReadOnly: *readonly, Timeout: *timeout,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if *asJSON {
		printJSON(map[string]any{"decision": decisionJSON(d), "target": res.Target.String(), "attempts": res.Attempts, "response": res.Response})
		return 0
	}
	fmt.Println(res.Text)
	if !*quiet {
		fmt.Fprintln(os.Stderr, dim(fmt.Sprintf("\n[%s · %s · %d tokens · %s]", res.Target, res.Model, res.Usage.Total(), res.Duration.Round(time.Millisecond))))
	}
	return 0
}

func loadAll(providers map[string]provider.Provider) (*config.Config, *usage.Store, error) {
	wd, _ := os.Getwd()
	cfg, err := config.Load(wd)
	if err != nil {
		return nil, nil, err
	}
	if err := cfg.Validate(providerOrder); err != nil {
		return nil, nil, err
	}
	store, err := usage.Open(usage.DefaultDir())
	if err != nil {
		return nil, nil, err
	}
	return cfg, store, nil
}

func installed(ctx context.Context, providers map[string]provider.Provider) map[string]bool {
	m := map[string]bool{}
	for name, p := range providers {
		m[name] = p.Available(ctx) == nil
	}
	return m
}

func decisionJSON(d router.Decision) map[string]any {
	chain := make([]string, len(d.Chain))
	for i, t := range d.Chain {
		chain[i] = t.String()
	}
	skipped := map[string]string{}
	for _, s := range d.Skipped {
		skipped[s.Target.String()] = s.Why
	}
	return map[string]any{"kind": d.Kind, "keywords": d.Keywords, "input_tokens": d.InputTokens,
		"rule": d.Rule, "forced": d.Forced, "chain": chain, "skipped": skipped}
}

// --- subcomandos ---

func cmdProviders(ctx context.Context) int {
	ps := registry()
	for _, name := range providerOrder {
		p := ps[name]
		if err := p.Available(ctx); err != nil {
			fmt.Printf("✗ %-7s %v\n", name, err)
			continue
		}
		fmt.Printf("✓ %s\n", name)
		models, err := p.Models(ctx)
		if err != nil {
			fmt.Printf("    (no se pudieron listar modelos: %v)\n", err)
			continue
		}
		for _, m := range models {
			fmt.Printf("    %-28s %s\n", m.ID, m.Name)
		}
	}
	return 0
}

func cmdQuota(args []string) int {
	store, err := usage.Open(usage.DefaultDir())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if len(args) > 0 && args[0] == "mark" {
		// batuta quota mark agy:claude-sonnet-4-6 [5h]  → avisar a mano de que no hay cuota
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "uso: batuta quota mark <proveedor[:modelo]> [duración, p.ej. 5h]")
			return 2
		}
		t, err := config.ParseTarget(args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 2
		}
		dur := 5 * time.Hour
		if len(args) > 2 {
			if dur, err = time.ParseDuration(args[2]); err != nil {
				fmt.Fprintln(os.Stderr, "error: duración no válida (ejemplos: 30m, 5h, 24h)")
				return 2
			}
		}
		if err := store.MarkExhausted(t, dur); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Printf("Marcado %s sin cuota durante %s.\n", usage.QuotaKey(t), dur)
		return 0
	}
	if len(args) > 0 && args[0] == "reset" {
		key := ""
		if len(args) > 1 {
			key = args[1]
		}
		if err := store.ResetQuota(key); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println("Cuota reiniciada.")
		return 0
	}
	st, err := store.Exhausted()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if len(st) == 0 {
		fmt.Println("Todos los destinos tienen cuota disponible.")
		return 0
	}
	for _, s := range st {
		fmt.Printf("✗ %-30s sin cuota hasta las %s\n", s.Key, s.Until.Local().Format("15:04"))
	}
	fmt.Println("\n(batuta quota reset [clave] para quitar la marca · batuta quota mark <destino> [5h] para añadir una)")
	return 0
}

func cmdConfig(args []string) int {
	wd, _ := os.Getwd()
	if len(args) > 0 && args[0] == "init" {
		global, _ := config.Paths(wd)
		if _, err := os.Stat(global); err == nil {
			fmt.Println("Ya existe:", global)
			return 0
		}
		if err := os.MkdirAll(filepath.Dir(global), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		if err := os.WriteFile(global, config.DefaultsYAML(), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		fmt.Println("Creado:", global, "— edítalo a tu gusto.")
		return 0
	}
	cfg, err := config.Load(wd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if err := cfg.Validate(providerOrder); err != nil {
		fmt.Fprintln(os.Stderr, "aviso:", err)
	}
	fmt.Println("Archivos cargados (el último manda):")
	for _, s := range cfg.Sources {
		fmt.Println("  ", s)
	}
	fmt.Println("\nReglas (en orden):")
	for _, r := range cfg.Rules {
		cond := []string{}
		if len(r.When.Kinds) > 0 {
			cond = append(cond, "tipo="+strings.Join(r.When.Kinds, "|"))
		}
		if r.When.MinInputTokens > 0 {
			cond = append(cond, fmt.Sprintf("entrada≥%d tokens", r.When.MinInputTokens))
		}
		fmt.Printf("  %-16s %-28s → %s\n", r.Name, strings.Join(cond, " "), targets(r.Use))
	}
	fmt.Printf("\nPor defecto: %s\n", targets(cfg.Default))
	fmt.Printf("Cooldown de cuota: %s\n", cfg.QuotaCooldown)
	if len(cfg.Disabled) > 0 {
		fmt.Printf("Desactivados: %s\n", strings.Join(cfg.Disabled, ", "))
	}
	return 0
}

func targets(ts []config.Target) string {
	s := make([]string, len(ts))
	for i, t := range ts {
		s[i] = t.String()
	}
	return strings.Join(s, " → ")
}

// --- utilidades ---

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func colorOK() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	st, err := os.Stderr.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func dim(s string) string {
	if !colorOK() {
		return s
	}
	return "\033[2m" + s + "\033[0m"
}

func yellow(s string) string {
	if !colorOK() {
		return s
	}
	return "\033[33m" + s + "\033[0m"
}

// simulatedQuota envuelve un proveedor y devuelve ErrQuota para los destinos
// indicados en BATUTA_SIMULATE_QUOTA (solo para demos y pruebas).
type simulatedQuota struct {
	provider.Provider
	keys []string
}

func (s *simulatedQuota) Run(ctx context.Context, req provider.Request) (*provider.Response, error) {
	key := usage.QuotaKey(config.Target{Provider: s.Name(), Model: req.Model})
	for _, k := range s.keys {
		if strings.TrimSpace(k) == key {
			return nil, fmt.Errorf("%s: %w (simulado)", key, provider.ErrQuota)
		}
	}
	return s.Provider.Run(ctx, req)
}

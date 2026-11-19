// batuta: orquestador de IAs por suscripción (Claude Code, Antigravity...).
// ⛔ Regla nº 1: nunca APIs de pago, solo las suscripciones que tenemos.
//
//	batuta                               interfaz interactiva (TUI)
//	batuta -c                            TUI continuando la última conversación
//	batuta "prompt"                      el router elige la IA y lo ejecuta
//	batuta "@agy:gemini-3.8-flash-low …" forzar proveedor[:modelo]
//	batuta -f informe.pdf "resume esto"  adjuntar archivos (la IA los lee)
//	batuta route "prompt"                ver qué IA elegiría, sin gastar cuota
//	batuta providers                     CLIs instaladas y sus modelos
//	batuta quota [mark|reset …]          ver / marcar / borrar destinos sin cuota
//	batuta config [init]                 ver config efectiva / crear la global
//	batuta flujos | flujo <n> "…" | plan "…"  trabajos de varios pasos (fase 3)
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Miguelas00/FusionIA/internal/app"
	"github.com/Miguelas00/FusionIA/internal/config"
	"github.com/Miguelas00/FusionIA/internal/orchestrator"
	"github.com/Miguelas00/FusionIA/internal/router"
	"github.com/Miguelas00/FusionIA/internal/tui"
	"github.com/Miguelas00/FusionIA/internal/usage"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var code int
	switch sub := firstArg(); sub {
	case "":
		stop() // la TUI gestiona Ctrl+C por su cuenta
		code = cmdTUI(tui.Options{})
	case "-c", "--continuar", "--continue":
		stop()
		code = cmdTUI(tui.Options{Continue: true})
	case "version", "--version", "-v":
		fmt.Println("batuta", app.Version)
	case "providers":
		code = cmdProviders(ctx)
	case "quota":
		code = cmdQuota(os.Args[2:])
	case "config":
		code = cmdConfig(os.Args[2:])
	case "route":
		code = cmdRun(ctx, os.Args[2:], true)
	case "uso", "usage":
		code = cmdUsage(os.Args[2:])
	case "flujos", "flows":
		code = cmdFlows()
	case "flujo", "flow":
		code = cmdFlow(ctx, os.Args[2:], false)
	case "plan":
		code = cmdFlow(ctx, os.Args[2:], true)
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
	fmt.Fprint(w, `batuta — dirige varias IAs usando tus suscripciones (nunca APIs de pago)

Uso:
  batuta                             interfaz interactiva
  batuta -c                          interfaz, continuando la última conversación de esta carpeta
  batuta [opciones] "prompt"         el router elige la IA y lo ejecuta
  batuta "@claude:opus prompt"       forzar proveedor[:modelo]
  batuta route [opciones] "prompt"   ver qué IA elegiría (no gasta cuota)
  batuta flujos                      lista los flujos (memoria, investigar, programar…)
  batuta flujo <nombre> [-f …] "…"   ejecuta un flujo de varios pasos (pide confirmación)
  batuta plan [-f …] "…"             divide la petición en pasos y los reparte entre IAs
                                     (-y sin preguntar · -dry-run solo el plan · -sin-cache rehacer todo)
  batuta providers                   CLIs instaladas y modelos disponibles
  batuta uso [-dias 7]               cuánto has gastado por IA, modelo, tipo y día
  batuta quota                       cuota de Claude (5 h / semana) y destinos sin cuota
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

func cmdTUI(opts tui.Options) int {
	st, err := os.Stdin.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice == 0 {
		fmt.Fprintln(os.Stderr, "La interfaz necesita una terminal. Para usar Batuta en scripts: batuta \"prompt\"")
		return 2
	}
	a, err := app.New(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if err := tui.Run(a, opts); err != nil {
		if errors.Is(err, tui.ErrRestart) { // /recompilar: arrancar la versión nueva, continuando la conversación
			if self, e := os.Executable(); e == nil {
				if e = syscall.Exec(self, []string{"batuta", "-c"}, os.Environ()); e != nil {
					fmt.Fprintln(os.Stderr, "no pude reiniciar:", e)
				}
			}
			return 0
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

// --- comando principal (no interactivo) ---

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
		fmt.Fprintln(os.Stderr, "Falta el prompt. (Sin argumentos, batuta abre la interfaz interactiva.)")
		usageText(os.Stderr)
		return 2
	}
	var forced *config.Target
	if *prov != "" {
		forced = &config.Target{Provider: *prov, Model: *model}
	} else if *model != "" {
		fmt.Fprintln(os.Stderr, "error: -model necesita -provider (o usa @proveedor:modelo)")
		return 2
	}

	task, err := app.Prepare(prompt, files, forced)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	task.ReadOnly = *readonly

	a, err := app.New(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	d, err := a.Decide(task)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}

	task.Light = app.LightForChat(d, task) && a.Cfg.LightModeOn()
	if task.Light && !dryRun {
		// Sin conversación que continuar: carpeta vacía (no carga el CLAUDE.md
		// del proyecto). Con Claude, ~4k tokens en vez de ~14k.
		if empty, err := os.MkdirTemp("", "batuta-ligero-"); err == nil {
			defer os.RemoveAll(empty)
			task.WorkDir = empty
		}
	}
	if dryRun {
		if *asJSON {
			printJSON(map[string]any{"decision": decisionJSON(d)})
		} else {
			fmt.Println(d.Explain())
		}
		return 0
	}
	if t0 := d.Chain[0]; usage.IsClaude(t0) && a.Cfg.WarnAt() > 0 {
		if est := a.Store.EstimateTask(t0, task.Light, d.InputTokens); est >= a.Cfg.WarnAt() {
			fmt.Fprintln(os.Stderr, yellow(fmt.Sprintf("⚠ Tarea cara: %s gastará unos %s tokens de tu cuota de Claude.", t0, usage.Thousands(est))))
			if st, _ := os.Stdin.Stat(); st != nil && st.Mode()&os.ModeCharDevice != 0 {
				fmt.Fprint(os.Stderr, "¿Seguir? [s/N] ")
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				if l := strings.ToLower(strings.TrimSpace(line)); l != "s" && l != "si" && l != "sí" && l != "y" {
					fmt.Fprintln(os.Stderr, "Cancelado: no se ha gastado nada. (Prueba con @agy:gemini-3.8-flash-high …)")
					return 0
				}
			}
		}
	}
	if !*quiet && !*asJSON {
		light := ""
		if task.Light {
			light = " · ⚡ modo ligero"
		}
		fmt.Fprintln(os.Stderr, dim(d.Explain()+light))
	}

	res, err := a.Run(ctx, task, d, app.RunOptions{
		Timeout: *timeout,
		OnFallback: func(from config.Target, err error) {
			if !*asJSON {
				fmt.Fprintln(os.Stderr, yellow(fmt.Sprintf("⚠ %s %s → pruebo el siguiente", from, app.FallbackReason(from, err))))
			}
		},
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
	ps := app.Registry()
	for _, name := range app.ProviderOrder {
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
		// batuta quota mark agy:gemini-3.8-flash-high [5h] → avisar a mano de que no hay cuota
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
	if l, ok := store.Limits("claude"); ok && len(l.Windows) > 0 {
		fmt.Println("Claude (tu suscripción):")
		for _, w := range l.Windows {
			if time.Now().After(w.ResetsAt) {
				fmt.Printf("  %-7s renovado (dato antiguo)\n", usage.WindowLabel(w.Name))
				continue
			}
			fmt.Printf("  %-7s %3.0f %% · se renueva %s\n", usage.WindowLabel(w.Name), w.Utilization*100, usage.ResetLabel(w.ResetsAt, time.Now()))
		}
		fmt.Println(dim(fmt.Sprintf("  (dato de %s; Batuta deja de usar Claude al llegar a parar_al)\n", l.Time.Local().Format("15:04"))))
	} else {
		fmt.Println(dim("Claude: cuota aún desconocida (se conoce tras la primera llamada).\n"))
	}
	st, err := store.Exhausted()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if len(st) == 0 {
		fmt.Println("Ninguna IA marcada sin cuota.")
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
	if err := cfg.Validate(app.ProviderOrder); err != nil {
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

// --- flujos y planes (fase 3) ---

func cmdFlows() int {
	wd, _ := os.Getwd()
	flows, err := orchestrator.LoadFlows(wd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	for _, f := range flows {
		fmt.Printf("%-12s %s\n", f.Name, f.Description)
		var steps []string
		for _, s := range f.Steps {
			steps = append(steps, s.Title)
		}
		fmt.Printf("%-12s %s\n", "", dim(strings.Join(steps, " → ")+"  ("+f.Source+")"))
	}
	fmt.Println(dim("\nTus flujos: " + strings.Join(orchestrator.FlowDirs(wd), " o ") + " (ver docs/flujos.md)"))
	return 0
}

func cmdFlow(ctx context.Context, args []string, auto bool) int {
	fs := flag.NewFlagSet("batuta", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var files multiFlag
	fs.Var(&files, "f", "")
	yes := fs.Bool("y", false, "")
	dry := fs.Bool("dry-run", false, "")
	noCache := fs.Bool("sin-cache", false, "")
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 2
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
	a, err := app.New(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}

	var p *orchestrator.Plan
	if auto {
		goal := strings.TrimSpace(strings.Join(positional, " "))
		if goal == "" {
			fmt.Fprintln(os.Stderr, `uso: batuta plan [-f archivo] [-y] "lo que quieres hacer"`)
			return 2
		}
		fmt.Fprintln(os.Stderr, dim("Planificando…"))
		p, _, err = orchestrator.AutoPlan(ctx, a, goal, files)
	} else {
		if len(positional) < 2 {
			fmt.Fprintln(os.Stderr, `uso: batuta flujo <nombre> [-f archivo] [-y] "petición"   (batuta flujos para verlos)`)
			return 2
		}
		flows, lerr := orchestrator.LoadFlows(a.WorkDir)
		if lerr != nil {
			fmt.Fprintln(os.Stderr, "error:", lerr)
			return 1
		}
		f, ok := orchestrator.FindFlow(flows, positional[0])
		if !ok {
			fmt.Fprintf(os.Stderr, "error: no existe el flujo %q (batuta flujos para verlos)\n", positional[0])
			return 2
		}
		p, err = f.Plan(strings.Join(positional[1:], " "), files, a.WorkDir)
	}
	if err == nil {
		err = p.Assign(a.Router)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}

	p.NoCache = *noCache
	fmt.Fprintln(os.Stderr, planText(p))
	if *dry {
		return 0
	}
	if !*yes {
		st, _ := os.Stdin.Stat()
		if st == nil || st.Mode()&os.ModeCharDevice == 0 {
			fmt.Fprintln(os.Stderr, "Para ejecutar sin preguntar usa -y.")
			return 2
		}
		fmt.Fprint(os.Stderr, "¿Ejecutar? [s/N] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if l := strings.ToLower(strings.TrimSpace(line)); l != "s" && l != "si" && l != "sí" && l != "y" {
			fmt.Fprintln(os.Stderr, "Cancelado.")
			return 0
		}
	}

	var mu sync.Mutex // los pasos en paralelo escriben a la vez
	say := func(s string) { mu.Lock(); fmt.Fprintln(os.Stderr, s); mu.Unlock() }
	n := len(p.Steps)
	run, err := orchestrator.Execute(ctx, a, p, orchestrator.Hooks{
		OnStepStart: func(i int, s *orchestrator.Step) {
			say(dim(fmt.Sprintf("▶ %d/%d %s (%s)…", i+1, n, s.Title, s.Target())))
		},
		OnFallback: func(i int, from config.Target, err error) {
			say(yellow(fmt.Sprintf("⚠ %d/%d %s %s → pruebo el siguiente", i+1, n, from, app.FallbackReason(from, err))))
		},
		OnStepDone: func(i int, r orchestrator.StepResult) {
			if r.Err != nil {
				say(fmt.Sprintf("✗ %d/%d %s: %v", i+1, n, r.Step.Title, r.Err))
				return
			}
			info := fmt.Sprintf("%d tokens · %s", r.Res.Usage.Total(), r.Res.Duration.Round(time.Second))
			if r.Res.Cached {
				info = "♻ de la caché (0 tokens)"
			}
			say(fmt.Sprintf("✓ %d/%d %s · %s · %s → %s", i+1, n, r.Step.Title, r.Res.Target, info, relTo(a.WorkDir, r.File)))
		},
	})
	var shown []orchestrator.StepResult
	if run != nil {
		for _, r := range run.Results {
			if r.Step.Show && r.Res != nil {
				shown = append(shown, r)
			}
		}
	}
	for _, r := range shown {
		if len(shown) > 1 {
			fmt.Printf("\n## %s\n\n", r.Step.Title)
		}
		fmt.Println(r.Res.Text)
	}
	if run != nil {
		fmt.Fprintln(os.Stderr, dim("\nResultados en "+relTo(a.WorkDir, run.Dir)))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

// planText: el plan en texto para la CLI.
func planText(p *orchestrator.Plan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Plan: %s  · %s\n", p.Goal, p.Source)
	for i, s := range p.Steps {
		marks := ""
		if s.Files && len(p.Files) > 0 {
			marks += " 📎"
		}
		if s.Edits {
			marks += " ✎ edita archivos"
		}
		if s.Light() {
			marks += " ⚡"
		}
		if len(s.Needs) > 0 {
			var nums []string
			for _, n := range s.Needs {
				nums = append(nums, fmt.Sprint(p.Index(n)+1))
			}
			marks += " (usa " + strings.Join(nums, ",") + ")"
		}
		fmt.Fprintf(&b, "  %d. %-36s → %s%s\n", i+1, s.Title, s.Target(), marks)
	}
	b.WriteString("Gasto: " + p.CostSummary())
	return b.String()
}

func relTo(base, p string) string {
	if r, err := filepath.Rel(base, p); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return p
}

func cmdUsage(args []string) int {
	fs := flag.NewFlagSet("uso", flag.ContinueOnError)
	days := fs.Int("dias", 7, "")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, "uso: batuta uso [-dias N]")
		return 2
	}
	store, err := usage.Open(usage.DefaultDir())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := today.AddDate(0, 0, -(*days - 1))
	es, err := store.Entries(since)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	var todays []usage.Entry
	for _, e := range es {
		if !e.Time.Before(today) {
			todays = append(todays, e)
		}
	}
	fmt.Println(usage.Report(usage.Summarize(todays, today), "Hoy", nil))
	fmt.Println()
	fmt.Println(usage.Report(usage.Summarize(es, since), fmt.Sprintf("Últimos %d días", *days), nil))
	return 0
}

// batuta: orquestador de IAs por suscripción (Claude Code, Antigravity...).
//
// Estado actual (fase 1, MVP): modo no interactivo para probar adaptadores.
//
//	batuta providers                         # qué CLIs hay y sus modelos
//	batuta -p "prompt" [-provider agy] [-model gemini-3.8-flash-low] [-json] [-readonly]
//
// La TUI interactiva (estilo Claude Code / agy) llega en la fase 2.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/Miguelas00/FusionIA/internal/provider"
	"github.com/Miguelas00/FusionIA/internal/provider/agy"
	"github.com/Miguelas00/FusionIA/internal/provider/claude"
)

func registry() map[string]provider.Provider {
	ps := []provider.Provider{claude.New(), agy.New()}
	m := make(map[string]provider.Provider, len(ps))
	for _, p := range ps {
		m[p.Name()] = p
	}
	return m
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if len(os.Args) > 1 && os.Args[1] == "providers" {
		os.Exit(cmdProviders(ctx))
	}

	prompt := flag.String("p", "", "prompt a ejecutar (modo no interactivo)")
	prov := flag.String("provider", "claude", "proveedor: claude | agy")
	model := flag.String("model", "", "modelo concreto (opcional)")
	readonly := flag.Bool("readonly", false, "modo plan / solo lectura")
	asJSON := flag.Bool("json", false, "salida en JSON normalizado")
	timeout := flag.Duration("timeout", 10*time.Minute, "tiempo máximo por tarea")
	flag.Parse()

	if *prompt == "" {
		fmt.Fprintln(os.Stderr, "La TUI interactiva aún no existe (fase 2). Usa: batuta -p \"...\" o batuta providers")
		flag.Usage()
		os.Exit(2)
	}

	p, ok := registry()[*prov]
	if !ok {
		fmt.Fprintf(os.Stderr, "proveedor desconocido: %q\n", *prov)
		os.Exit(2)
	}
	resp, err := p.Run(ctx, provider.Request{Prompt: *prompt, Model: *model, ReadOnly: *readonly, Timeout: *timeout})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(resp)
		return
	}
	fmt.Println(resp.Text)
	fmt.Fprintf(os.Stderr, "\n[%s %s · %d tokens · %s]\n", resp.Provider, resp.Model, resp.Usage.Total(), resp.Duration.Round(time.Millisecond))
}

func cmdProviders(ctx context.Context) int {
	for _, name := range []string{"claude", "agy"} {
		p := registry()[name]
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

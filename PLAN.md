# Plan de ataque — Batuta (antes FusionIA)

**⛔ REGLA Nº 1: NUNCA usar APIs de pago.** Solo las suscripciones que tenemos, vía sus CLIs oficiales. Ver CONTEXT_IA.md.

## Contexto
Orquestador de terminal en Go que combina IAs por suscripción (`claude`, `agy`, más en el futuro)
para ahorrar tokens y usar lo mejor de cada una, automático por defecto y controlable a mano.
Ya existe la base (fase 0): interfaz `Provider` (`internal/provider/provider.go`), ejecución segura
(`internal/provider/exec.go`), adaptadores `claude` y `agy`, comando `fusion` mínimo (hoy `batuta`) y `CONTEXT_IA.md`.

El usuario pide: plan por partes, **aprobación antes de cada fase**, **poder ver lo que llevamos**
periódicamente para cambiar cosas, y un **nombre**.

## Cómo trabajamos (reglas para todas las fases)
- **Puerta de aprobación**: al terminar cada fase presento (1) qué se hizo, (2) demo, (3) decisiones
  tomadas, (4) plan detallado de la siguiente fase. No empiezo la siguiente sin visto bueno.
- **Rama + PR por fase** (`fase-N-...` → PR a `main`): el PR es el sitio para revisar y comentar;
  aprobar = merge. El amigo puede revisar igual.
- **Checkpoints visuales**: a mitad de las fases grandes (2 y 3) enseño un avance aunque esté a medias,
  para corregir rumbo pronto.
- **Demo grabada**: cada fase deja un `demos/fase-N.tape` (herramienta `vhs` de charmbracelet) que
  genera un GIF reproducible de cómo se ve/usa.
- `CONTEXT_IA.md` se actualiza al final de cada fase (estado, bitácora, decisiones).

## Fase 0.5 — Nombre: **Batuta** (elegido)
- Renombrar binario (`cmd/batuta`), textos, README, CONTEXT_IA, carpeta local de datos (`.batuta/`).
- Copiar este plan de ataque al repo (`PLAN.md`, enlazado desde `CONTEXT_IA.md`) para que tu amigo lo vea.
- El repo en GitHub y el module path (`github.com/Miguelas00/FusionIA`) solo cambian si el dueño
  (Miguelas00) renombra el repo; GitHub redirige el nombre viejo.

## Fase 1 — Núcleo: configuración, router y control manual
Objetivo: `nombre "prompt"` elige solo la mejor (proveedor, modelo) y explica por qué; el usuario puede forzar.
1. `internal/config`: YAML (`gopkg.in/yaml.v3`). Defaults embebidos + global `~/.config/batuta/config.yaml`
   + proyecto `.batuta/config.yaml` (el más específico gana). Preferencias, reglas, cadena de fallback.
2. `internal/router`: `Route(task) → Decision{Provider, Model, Reason}`. Señales: tamaño de entrada/archivos,
   tipo de tarea (heurística por palabras clave: leer/resumir, planificar, programar, revisar, simple),
   preferencias del usuario, estado de cuota. Reglas ordenadas y configurables.
3. Override manual: `@claude`, `@agy`, `@agy:gemini-3.8-flash-low` dentro del prompt, y flags.
4. `internal/usage`: registro `.batuta/usage.jsonl` (tokens por proveedor/modelo) + estado de cuota
   (marcar agotado al recibir `provider.ErrQuota`, reintentar tras un tiempo).
5. Fallback automático: si un proveedor da `ErrQuota` → siguiente de la cadena (p.ej. Claude Code →
   Claude vía agy → Gemini Flash).
6. `--dry-run` / `--explain`: muestra la decisión sin gastar cuota.
**Demo**: tabla de 10 prompts de ejemplo con la decisión del router; una llamada real; fallback simulado.
**Hecho cuando**: tests de router (tabla) y config (mezcla) pasan; demo grabada.

## Fase 2 — Interfaz de terminal (estilo Claude Code / agy)
Objetivo: abrir `batuta` y chatear con una TUI cómoda.
1. Bubble Tea + Lip Gloss + Bubbles + Glamour: historial, input multilínea, markdown renderizado.
2. Barra de estado: proveedor/modelo activo, modo (auto/manual), tokens de la sesión.
3. Respuestas en vivo: añadir `RunStream` a los adaptadores usando `--output-format stream-json`
   (soportado por ambas CLIs) para ver progreso/herramientas mientras trabajan.
4. Comandos: `/model`, `/provider`, `/auto`, `/usage`, `/help`, `/clear`; selector de modelo con flechas.
5. Sesiones: reanudar conversación por proveedor (`--resume` / `--conversation`).
**Checkpoint visual a mitad**: TUI básica funcionando sin streaming → feedback de estilo.
**Demo**: GIF de una conversación cambiando de IA.

## Fase 3 — Orquestación (el corazón del proyecto)
Objetivo: una petición compleja se divide en pasos repartidos entre IAs.
1. Planificador: Gemini Flash Low genera el plan en JSON estructurado (pasos, dependencias, tipo de tarea)
   con `--json-schema`; la IA de cada paso la asigna el router de Batuta.
2. Pantalla "aprobar plan" en la TUI: ver pasos y cambiar la IA/modelo de cualquiera antes de ejecutar.
3. Ejecutor: grafo de pasos, pasos independientes en paralelo (goroutines), progreso en vivo.
4. Espacio compartido `.batuta/runs/<id>/`: salida de cada paso en archivos; entre IAs se pasan
   **resúmenes y rutas**, no textos completos.
5. Flujos predefinidos en YAML: `investigar`, `programar`, `documento`, `revisar`
   (y que el usuario pueda crear los suyos).
**Checkpoint visual a mitad**: plan generado + pantalla de aprobación, aún sin ejecutor paralelo.
**Demo**: caso real "lee esta documentación y planifica X".

## Fase 4 — Ahorro avanzado y estadísticas
1. Caché por hash (tarea + entradas + modelo).
2. Reducir coste fijo por llamada (~20k tokens Claude, ~10k agy): reutilizar sesiones, flags de modo
   mínimo cuando la tarea es solo texto, agrupar subtareas pequeñas en una llamada.
3. Estimación de tokens antes de llamar y aviso si una tarea es cara.
4. `/usage` con estadísticas por IA/modelo/día y cuánto se ahorró frente a "todo con el modelo top".
**Demo**: mismo flujo antes/después con comparación de tokens.

## Fase 5 — Más IAs y distribución
1. Adaptadores **solo con suscripciones o gratis/locales**: Gemini CLI (cuenta Google), Codex CLI (suscripción ChatGPT), Ollama (local, gratis). Cada adaptador nuevo debe pasar el bloqueo de APIs de pago.
2. Explorar `agy acp` (Agent Client Protocol) para sesiones persistentes sin relanzar procesos.
3. Releases con GoReleaser (binarios Linux/macOS/Windows) + script de instalación.
**Demo**: router usando 3+ IAs.

## Archivos clave
- Reutilizar: `internal/provider/provider.go` (interfaz, `ErrQuota`), `internal/provider/exec.go` (`Exec`, `LookPath`),
  adaptadores en `internal/provider/{claude,agy}/`.
- Nuevos: `internal/{config,router,usage,tui,orchestrator,workspace,cache}/`, `demos/*.tape`.
- Mantener al día: `CONTEXT_IA.md`.

## Verificación (cada fase)
- `go vet ./... && go test ./...` (tests de tabla para router/config/planificador; fixtures de salidas reales).
- Build y prueba manual con llamadas reales a `claude` y `agy` (prompts mínimos para no gastar cuota).
- Generar GIF de la demo con `vhs`.
- PR de la fase con resumen + GIF → visto bueno del usuario → merge.

## Primera acción tras aprobar este plan
Fase 0.5 (renombrar) + arrancar Fase 1 en la rama `fase-1-router`. Al acabar la Fase 1 paro y presento.

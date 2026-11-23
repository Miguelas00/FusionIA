# Batuta

**⛔ REGLA Nº 1: NUNCA usar APIs de pago.** Solo las suscripciones que tenemos, vía sus CLIs oficiales. Ver CONTEXT_IA.md.

Orquestador de terminal que dirige varias IAs (Claude Code, Antigravity y más)
**usando tus suscripciones**, no APIs: cada tarea va a la IA que mejor y más
barato la hace, de forma automática, y siempre puedes forzar la elección.

> Estado: fase 5 (programar + distribución). **Roadmap: [ROADMAP.md](ROADMAP.md).** Fase 4 (ahorro: modo ligero, cuota real de Claude, caché, estadísticas y avisos de gasto). Ver [PLAN.md](PLAN.md) y [CONTEXT_IA.md](CONTEXT_IA.md).

![Demo de Batuta](demos/fase-2.gif)

## Instalación
```bash
curl -fsSL https://raw.githubusercontent.com/Miguelas00/FusionIA/main/install.sh | sh
```
Descarga el binario de la última release (verifica su suma SHA-256) en `~/.local/bin`. Linux y macOS; en Windows,
descarga el `.zip` de la página de Releases. Las releases se crean con una etiqueta: `git tag v0.3.0 && git push --tags`.

## Requisitos (si compilas tú)
- [mise](https://mise.jdx.dev) (instala la versión de Go del proyecto)
- `claude` (Claude Code) y/o `agy` (Antigravity) instalados y con sesión iniciada

## Uso
```bash
mise install
go build -o bin/batuta ./cmd/batuta

./bin/batuta                                         # interfaz interactiva (estilo Claude Code)
./bin/batuta "Planifica la migración a Postgres"     # el router elige (→ claude:opus)
./bin/batuta "Resume esto" -f informe.md             # (→ agy:gemini-3.8-flash-medium)
./bin/batuta "@claude:haiku traduce: hola"           # forzar IA y modelo
./bin/batuta route "Revisa este código"              # ver la decisión sin gastar cuota
./bin/batuta providers | quota | config [init]
```

### Trabajos de varios pasos (fase 3)
```bash
./bin/batuta flujos                                          # memoria, investigar, programar…
./bin/batuta flujo memoria -f enunciado.pdf "Práctica 3"     # Gemini lee → Opus redacta → Gemini revisa
./bin/batuta plan "Investiga X y escríbeme un informe"       # Batuta divide la tarea en pasos
```
En la interfaz: `/flujo memoria …` o `/plan …`, revisas el plan (←→ cambia la IA de un paso) y Enter.
Puedes crear tus propios flujos: ver [docs/flujos.md](docs/flujos.md).

![Demo de la fase 3](demos/fase-3.gif)

### Programar (fase 5)
Dentro de un repo git, Batuta edita tu código y te protege:
```text
› arregla el bug de la función Suma, el test falla      (→ Gemini Flash: cambio normal)
  ✏ Cambios: 1 archivo +1 −1
  ✓ Verificado (go test ./... · 200ms)
```
`/editar` activa o desactiva las ediciones · `/diff` enseña el cambio · `/deshacer` vuelve atrás ·
`/verificar` compila y prueba · `/recompilar` recompila Batuta y se reinicia. Si la verificación falla, la IA recibe el
error y lo arregla sola (hasta 2 veces). El router reparte por dificultad: pequeño/normal → Gemini, difícil → Sonnet,
enorme → Opus. Configura `verificar:`, `autocorregir:` y `editar:` en `.batuta/config.yaml`. Ver [ROADMAP.md](ROADMAP.md).

### Ahorro (fase 4)
```bash
./bin/batuta uso          # cuánto has gastado por IA, modelo, tipo y día
./bin/batuta quota        # cuota de Claude: límite de 5 h y semanal, y cuándo se renuevan
```
- ⚡ **Modo ligero**: las tareas de solo texto van sin herramientas (Claude: ~34k → ~4k tokens por llamada).
- Batuta **deja de usar Claude al 95 %** de cualquiera de sus límites y pasa a Gemini.
- ♻ **Caché**: relanzar un plan reutiliza los pasos ya hechos.
- ⚠ Si una tarea de Claude va a gastar mucho, **pregunta antes** (o te deja hacerla con Gemini).

Las reglas se cambian con `batuta config init` (crea `~/.config/batuta/config.yaml`)
o con `.batuta/config.yaml` dentro de un proyecto.

# CONTEXT_IA — Estado, plan y decisiones de Batuta

> **Plan de ataque por fases: [PLAN.md](PLAN.md).**
>
> **Léeme primero.** Este archivo es la memoria compartida del proyecto, tanto
> para nosotros como para cualquier IA que trabaje en el repo. **Actualízalo al
> terminar cada sesión de trabajo** (sección "Estado actual" + "Bitácora").

---

## ⛔ REGLA Nº 1 — NUNCA APIs DE PAGO

Batuta usa **única y exclusivamente las suscripciones que ya tenemos** (Claude Pro,
Antigravity/Google) a través de sus CLIs oficiales. **Prohibido**: claves de API,
SDKs de pago, Bedrock/Vertex, proveedores que cobren por token, o cualquier cosa
que pueda generar un cargo. Si una tarea no se puede hacer con lo que tenemos,
no se hace (o se usa otra IA de las que tenemos).

Cómo lo garantiza el código (`internal/provider/nopaid.go`):
- A las CLIs **nunca** les llega ninguna variable de API (`ANTHROPIC_API_KEY`,
  `GEMINI_API_KEY`, `*_API_KEY`, Bedrock, Vertex…): se eliminan del entorno.
  Comprobado: `claude` con una clave en el entorno pasa a `authMethod: api_key` (pago);
  a través de Batuta sigue en `claude.ai` (suscripción).
- Antes de usar `claude` se verifica `claude auth status` → solo se permite
  `authMethod: claude.ai` + suscripción. Si no, se bloquea (`ErrPaidAPI`).
- `agy` no tiene comando de estado; la protección es quitar `GEMINI_API_KEY` /
  `GOOGLE_API_KEY` del entorno (su modo "API key" depende de ellas).

---

## 1. Qué es Batuta

Un orquestador de terminal (estilo Claude Code / agy) que **combina varias IAs
usando las suscripciones del usuario, no APIs de pago por token**. Ejemplo:
Gemini lee 300 páginas de documentación → Claude hace el plan → una IA barata
ejecuta subtareas → otra revisa.

**Objetivos**
1. **Ahorrar cuota/tokens**: cada tarea va a la IA/modelo más barato que la haga bien.
2. **Lo mejor de cada IA**: contexto enorme de Gemini, razonamiento/código de Claude, etc.
3. **Automático por defecto, controlable siempre**: el router decide solo, pero el
   usuario puede forzar IA/modelo, aprobar el plan o cambiar reglas.
4. **Extensible**: añadir una IA nueva = escribir un adaptador, nada más.

**Regla legal (términos de servicio)**: Batuta **solo ejecuta las CLIs
oficiales** (`claude`, `agy`, …) en la máquina del usuario y con su propia sesión.
**Nunca** extraer tokens OAuth, llamar a endpoints internos, hacer de proxy,
compartir cuentas ni ofrecerlo como servicio en la nube con suscripciones ajenas.

---

## 2. Decisiones tomadas (y por qué)

| Decisión | Elección | Motivo |
|---|---|---|
| Nombre | **Batuta** (comando `batuta`) | La batuta del director: dirige varias IAs como una orquesta. El repo sigue llamándose FusionIA (renombrarlo es cosa del dueño; GitHub redirige). |
| Forma de trabajar | **Rama + PR por fase**, demo grabada, visto bueno antes de seguir | El usuario aprueba cada fase; checkpoints visuales a mitad de las fases grandes. Ver PLAN.md. |
| Lenguaje | **Go** | Binario único sin runtime (fácil de distribuir), rápido, concurrencia nativa (goroutines para varias IAs en paralelo), tipado y memoria segura, biblioteca estándar muy completa. |
| TUI (fase 2) | **Bubble Tea + Lip Gloss + Bubbles + Glamour** (charmbracelet) | El estándar en Go para TUIs modernas tipo Claude Code / agy; Glamour renderiza markdown. |
| Versión de Go | Fijada en `mise.toml` (1.27.4) | Mismo toolchain para los dos. |
| Integración con IAs | Ejecutar CLIs oficiales en modo no interactivo con salida JSON | Cumple ToS, no depende de APIs, parseo fiable. |
| Proveedores iniciales | `claude` (Claude Code) y `agy` (Antigravity) | Son las suscripciones que tenemos. Gemini CLI no se usa por ahora. |
| Unidad de routing | **(proveedor, modelo)** | `agy` también da Claude Sonnet/Opus con la cuota de Google → si se agota Claude Code, se puede seguir con Claude vía agy. |
| Estrategia de reparto | **Universidad (prácticas, memorias, TFG) y planificar → Opus**; **programar y redactar → Sonnet**; **todo lo demás → Gemini Flash**; plan B de Claude = Gemini | Flash tiene cuota de sobra y menos coste fijo por llamada; Claude Pro es justo y su cuota es de toda la cuenta. Claude/GPT-OSS de agy no tienen cuota en nuestro plan → desactivados por defecto. |
| Memoria de conversación | Cada IA **reanuda su propia sesión** (`--resume` / `--conversation`); a la que entra a mitad se le pasa **solo lo que se perdió** (máx. ~16k caracteres, mensajes recortados a 2.500) | No reenviar nunca la conversación entera: ahorra tokens. Verificado con Claude y agy. |
| Seguimientos | Un mensaje sin tipo claro ("hazlo más corto") **sigue con la misma IA** | Evita cambios de IA innecesarios (cada cambio cuesta pasar contexto). |
| Universidad | Hace falta una palabra **fuerte** (práctica, memoria, TFG, TFM, enunciado, rúbrica, entregable); "asignatura", "profesor"… solo suman | Una mención suelta ("mi asignatura favorita") no debe gastar Opus. |
| Orquestación | Flujos YAML + planificador automático; **la IA de cada paso la decide el router**, no el planificador; el usuario aprueba el plan | Control y gasto predecible. El planificador solo propone pasos y tipos. |
| Planificador | **Gemini Flash Low** en carpeta vacía con `--json-schema` | Flash High piensa de más (~160 s, 29k tokens) para el mismo plan; Low tarda ~7 s. Carpeta vacía: no se pone a explorar. |
| Paso a paso | Cada paso recibe **solo los resultados** de los pasos que necesita (máx. 24k caracteres cada uno) y los adjuntos solo si los lee | El caro (Opus) nunca recibe el material completo, solo la ficha de Gemini. |
| Modo ligero | Solo en tareas claramente de texto (palabras clave de traducir/redactar, o pasos de flujo sin archivos); en el chat se queda en la carpeta del proyecto | Las sesiones de Claude van ligadas a la carpeta: cambiarla rompería `--resume`. Ante la duda, con herramientas. |
| Cuota | Fuente: `rate_limit_event` de Claude; parar al 95 % | Mejor no llegar al tope (y nunca al uso extra de pago). |
| Caché | Solo planes/planificador, 24 h | En el chat repetir una pregunta suele significar "otra respuesta". |
| Router v1 | **Reglas por palabras clave + tamaño de entrada**, sin llamar a ninguna IA para decidir | Decidir no gasta cuota y es predecible. Las reglas viven en YAML y el usuario las cambia. |
| Estado de cuotas y uso | **Global** en `~/.local/state/batuta/` (`quota.json`, `usage.jsonl`), no por proyecto | Las cuotas son de la cuenta, no del proyecto. `BATUTA_STATE_DIR` lo cambia (tests/demos). |
| Cuota de Claude | Por **cuenta** (si se agota, todos sus modelos); en agy, por **modelo** | Así funciona cada suscripción. Configurable en `internal/usage` (`accountWide`). |
| Errores y fallback | Cuota agotada / sin sesión / no instalada → **siguiente IA**. Cualquier otro error → para | No gastar cuota de otra IA repitiendo un fallo que no es de cuota. Si el usuario fuerza una IA, nunca se cambia. |
| Seguridad de ejecución | Nunca `sh -c`; argumentos directos; límite de salida; timeouts; sin `--dangerously-skip-permissions` por defecto | Evitar inyección de comandos y procesos descontrolados. |

---

## 3. Arquitectura

```
Usuario (TUI / CLI)
      │
 ORQUESTADOR   divide la petición en tareas y las encadena (flujos)
      │
   ROUTER      elige (proveedor, modelo) por reglas + cuotas + coste; el usuario puede forzar
      │
 ADAPTADORES   claude · agy · (futuro: gemini, codex, ollama…)  → interfaz provider.Provider
      │
 ESPACIO COMPARTIDO  .batuta/: plan, resúmenes, caché, registro de uso
```

**Ideas clave de ahorro**
- Pasar **resúmenes**, no textos completos, entre IAs.
- Compartir por **archivos** en `.batuta/` en vez de reenviar contexto en cada prompt.
- **Reanudar sesiones** (`--resume` / `--conversation`) en lugar de abrir nuevas.
- **Caché** por hash (tarea + entradas).
- **Pocas llamadas**: cada llamada tiene un coste fijo alto (ver §5).

**Control del usuario**
- `@claude …`, `@agy:gemini-3.8-flash-low …` para forzar.
- Preferencias en config (`siempre claude para código`).
- Modo "aprobar plan" antes de ejecutar.
- El router siempre explica su elección.

---

## 4. Estructura del repo

```
cmd/batuta/main.go              CLI: TUI (sin argumentos, -c para continuar), prompt, route, providers, quota, config
internal/cache/                 caché de pasos de planes (24 h)
internal/orchestrator/          planes, flujos (flows/*.yaml embebidos), planificador automático y ejecutor
internal/conversation/          conversaciones: turnos, sesiones por IA, contexto perdido, guardado en disco
internal/app/                   une proveedores + config + router + cuotas (lo usan CLI y TUI)
internal/tui/                   interfaz interactiva (Bubble Tea)
internal/provider/provider.go   interfaz Provider + tipos + errores (ErrQuota, ErrAuth, ErrNotInstalled)
internal/provider/exec.go       ejecución segura de CLIs (sin shell, límites, detección de "inicia sesión")
internal/provider/claude/       adaptador Claude Code
internal/provider/agy/          adaptador Antigravity
internal/gitsafe/               foto de seguridad del proyecto con git (diff / deshacer)
internal/verify/                compila y prueba tras editar; autocorrección
internal/config/                config YAML (defaults.yaml embebido + global + proyecto)
internal/router/                clasificador de tareas, reglas, @override, explicación
internal/runner/                ejecuta la cadena con fallback y registra uso
internal/usage/                 usage.jsonl + quota.json (estado global)
demos/fase-N.sh / .tape         demo reproducible de cada fase (vhs → GIF)
docs/flujos.md                  cómo crear flujos propios; docs/ejemplos/ con flujos de ejemplo
PLAN.md                         plan de ataque por fases
CONTEXT_IA.md                   ESTE archivo
CLAUDE.md / AGENTS.md           apuntan aquí para que Claude Code y agy lo lean solos
```

Previsto: `internal/orchestrator/` y `internal/workspace/` (fase 3), `internal/cache/` (fase 4).

---

## 5. Datos verificados de las CLIs (2026-11-19)

**Claude Code** `claude` (v2.1.328)
- Llamada: `claude -p --output-format json [--model opus|sonnet|haiku] [--resume <id>] [--permission-mode plan]`, **prompt por stdin**.
- JSON: `result`, `session_id`, `is_error`, `subtype`, `usage{input_tokens, output_tokens, cache_read_input_tokens, cache_creation_input_tokens}`, `modelUsage{<modelo>: …}`.
- Coste fijo observado: **~20k tokens por llamada** (system prompt, mayormente en caché). ~6 s con haiku.
- No hay comando para listar modelos → usamos alias.

**Antigravity** `agy` (v1.5.12)
- Llamada: `agy --print=<prompt> --output-format json [--model X] [--conversation <id>] [--mode plan]`.
- ⚠️ **No lee el prompt por stdin** y `-p` seguido de otro flag falla: el prompt debe ir pegado (`--print=...`). Límite práctico ~128 KB por argumento en Linux → para documentos grandes, pasar **rutas de archivos**, no el contenido.
- JSON: `conversation_id`, `status` ("SUCCESS"), `response`, `usage{input_tokens, output_tokens, thinking_tokens, cache_read_tokens, total_tokens}`.
- `agy models` (formato `id<TAB>nombre`). Con nuestra suscripción: `gemini-3.8-flash-{high,medium,low}`, `claude-sonnet-4-6`, `claude-opus-4-6-thinking`, `gpt-oss-120b-medium`. **No hay Gemini Pro.**
- Coste fijo observado: **~10k tokens por llamada**; latencia alta (~25 s con flash-low).
- Extras útiles: `--json-schema` (salida estructurada), `agy acp` (servidor Agent Client Protocol, para integración persistente futura).

---

## 6. Roadmap

### Fase 0 — Base ✅
- [x] Repo, Go con mise, estructura, CONTEXT_IA.md

### Fase 1 — Núcleo: config, router y control manual ✅ (aprobada y mergeada, PR #1)
- [x] Interfaz `Provider` + adaptadores `claude` y `agy`
- [x] Config (`~/.config/batuta/config.yaml` + `.batuta/config.yaml`), `batuta config [init]`
- [x] Router v1 por reglas (tipo de tarea + tamaño de entrada) con explicación
- [x] `@proveedor[:modelo]` y `-provider/-model` para forzar
- [x] Fallback automático (cuota / sin sesión / no instalada) + memoria de cuota (`batuta quota`)
- [x] Registro de uso en `usage.jsonl`
- [x] Adjuntos `-f` (la IA los lee del disco; cuentan para el tamaño de entrada)
- [x] `batuta route` / `-dry-run` (decidir sin gastar)
- [x] **Bloqueo de APIs de pago** (entorno limpio + verificación de suscripción de Claude)
- [x] `batuta quota mark <destino> [5h]` para avisar a mano de que una IA está sin cuota
- [ ] GIF de la demo (falta instalar `vhs` + `ttyd`; el script `demos/fase-1.sh` ya funciona)

### Fase 2 — TUI estilo Claude Code (rama `fase-2-tui`, PR #2) — núcleo hecho, esperando visto bueno
- [x] `batuta` abre la TUI (Bubble Tea + Lip Gloss + Glamour); `batuta -c` continúa la última conversación
- [x] Estilo Claude Code/agy: conversación en el historial de la terminal + zona fija abajo
- [x] Tarjeta de bienvenida con logo arriba a la derecha, IAs disponibles, modo, carpeta y conversación
- [x] Caja de texto abajo del todo, crece con el texto; barra de estado (AUTO/MANUAL, tokens, última IA)
- [x] Menú al escribir `/` (comandos), `/usar ` (IAs con flechas) , `/reanudar ` (conversaciones) y `@` (IA para un mensaje)
- [x] **Memoria de conversación**: cada IA reanuda su sesión; si entra otra IA recibe solo lo que se perdió (recortado);
      los seguimientos sin tipo claro siguen con la misma IA; guardadas en disco (0600), `/nueva`, `/reanudar`
- [x] Comandos: /ayuda /usar /auto /nueva /reanudar /adjuntar /quitar /modelos /ruta /uso /cuota /limpiar /salir
- [x] Respuestas en vivo (`stream-json`): vista previa con las últimas líneas + qué está haciendo la IA (leyendo, editando…)
- [x] Pantalla limpia al entrar
- [x] Adjuntar archivos desde la TUI: `/adjuntar` con explorador de carpetas en el menú, `/quitar`; la IA los lee del disco
- [x] GIF de la demo: `demos/fase-2.gif` (grabar: `mise exec vhs@0.12.1 ttyd@1.7.7 -- vhs demos/fase-2.tape`, usa solo Gemini)

### Fase 3 — Orquestación (rama `fase-3-orquestacion`, PR #3) — completa, esperando visto bueno
**Primera mitad (hecha):**
- [x] `internal/orchestrator`: planes con pasos, dependencias, validación (ciclos, máx. 8) y asignación de IA por el router
- [x] Flujos incluidos (YAML embebido): `memoria`, `investigar`, `programar`; el usuario puede añadir los suyos
      en `~/.config/batuta/flujos/` o `.batuta/flujos/` (mismo nombre = sustituye al incluido)
- [x] Planificador automático `/plan`: Gemini Flash Low + `--json-schema` en carpeta vacía (~7 s, ~11k tokens)
- [x] Pantalla de aprobación en la TUI: ↑↓ paso, ←→ cambiar IA, `e` instrucciones, Enter ejecutar, Esc cancelar; gasto previsto
- [x] Ejecutor secuencial: cada paso recibe solo los resultados que necesita; adjuntos solo a los pasos que leen;
      salidas en `.batuta/runs/<fecha>-<título>/` (plan.md + un .md por paso); solo pasos `edits` pueden editar
- [x] Progreso en vivo (✓ ⠸ ·) y resultado final en markdown; el resultado entra en la conversación (se puede seguir)
**Segunda mitad (hecha):**
- [x] Pasos independientes en paralelo (máx. 3); si uno falla se cancelan los demás
- [x] CLI: `batuta flujos`, `batuta flujo <nombre> "…"`, `batuta plan "…"` (con confirmación o `-y`, `-dry-run`)
- [x] Guía `docs/flujos.md` + ejemplo `docs/ejemplos/estudiar.yaml` (validado por test)
- [x] GIF de la demo (`demos/fase-3.gif`)

### Fase 4 — Ahorro y estadísticas (rama `fase-4-ahorro`, PR #4) — completa, esperando visto bueno
- [x] **Modo ligero** (⚡): tareas de solo texto sin herramientas ni MCP (`--tools "" --strict-mcp-config`) y, si no hay
      sesión que mantener, en carpeta vacía. Claude: ~34k → ~3,7k tokens por llamada. Pasos de flujo que no leen archivos
      (Opus redactando la memoria) ≈ 7k. `modo_ligero: false` lo desactiva. ⛔ Nunca `--bare` (exige API key de pago).
- [x] **Cuota real de Claude** leída del `rate_limit_event` de stream-json (5 h y semanal + renovación): barra de estado,
      bienvenida, `/cuota`, `batuta quota`. El router deja de usar Claude al llegar a `parar_al` (95 %).
      ⛔ Si la cuenta empieza a cobrar «uso extra» (overage), se bloquea Claude.
- [x] **Estadísticas**: `/uso` y `batuta uso [-dias N]` (por IA, modelo, tipo, día; % hecho por Gemini; ahorro del modo ligero)
- [x] **Caché** de pasos de planes y planificador (24 h, `cache_horas`): relanzar un plan reutiliza pasos idénticos
      (clave incluye el contenido de los adjuntos). `n` en la aprobación / `-sin-cache` para rehacer.
- [x] **Avisos de gasto**: estimación por llamada con la mediana de tu uso real; si una tarea de Claude supera `aviso_tokens`
      (100k) se pide confirmación (Enter / `g` = hacerla con Gemini / Esc). El plan enseña la estimación por paso.
- [ ] Cuota de agy: su CLI no la informa (solo la app); pendiente si algún día la expone

### Fase 5 — Más IAs
- [ ] Gemini CLI, Codex CLI (ChatGPT), Ollama (local, gratis)
- [ ] Explorar ACP (`agy acp`) para sesiones persistentes sin relanzar procesos

---

## 7. Estado actual y siguiente paso

**Estado**: Fases 0-4 mergeadas (PR #4 mergeado el 2026-11-19). Rama `fase-5-mas-ias` creada desde `main`.
**Decisión del usuario**: solo tiene suscripciones de **Claude Pro y Google/Gemini (vía agy)**. **No hay ChatGPT → Codex
descartado** (sería API de pago). **Su PC no soporta modelos locales → Ollama descartado.** Gemini CLI no está instalado
(hay `~/.gemini/oauth_creds.json` de un uso anterior, pero el shim de mise no tiene versión): opcional, solo si aporta
Gemini Pro. Fase 5 reducida a: distribución (GoReleaser + instalador), explorar `agy acp` y, opcional, Gemini CLI.

**Fase 5 (rama `fase-5-mas-ias`, PR #5) — hecha, esperando visto bueno.** El usuario quiere usar Batuta **sobre todo para
programar** (LunaWindow, trabajos de programación). Hecho: modo editar (`/editar`), foto de seguridad con git
(`internal/gitsafe`: `/diff`, `/deshacer`), verificación + autocorrección (`internal/verify`, config `verificar`/`autocorregir`),
router de código por dificultad (`router/level.go`, reglas `programar-*`: pequeño/normal → Gemini, difícil → Sonnet,
enorme → Opus), `/verificar`, `/recompilar` (reinicia con `-c`), distribución (GoReleaser, `release.yml` solo con etiqueta,
`install.sh`), exploración `agy acp` (`docs/acp.md`). Hallazgo clave: **agy en `--print` no puede pedir permiso para
ejecutar comandos y se detiene sin respuesta** → en modo editar se le pide que solo edite archivos (Batuta verifica).
Descartados: Codex (sin ChatGPT), Ollama (PC sin recursos), Gemini CLI (no funciona). **No crear etiquetas `v*` sin que lo pida.**
**Roadmap completo y siguiente trabajo: [ROADMAP.md](ROADMAP.md).** Falta probar el modo editar con Claude (solo se probó con Gemini).

**Siguiente paso**: ver ROADMAP.md (sección A: programar «increíble»); el usuario hará retoques y dará el visto bueno al PR #5.

**Forma de trabajar acordada con el usuario** (respetarla en los próximos chats):
- Responder siempre en **español**.
- Por fases: rama + PR por fase, checkpoint visual a mitad de las fases grandes, **visto bueno antes de seguir**.
- Subir cada avance a GitHub (commits pequeños) y actualizar este archivo al acabar.
- Probar con Gemini (`@agy:gemini-3.8-flash-low`) o `batuta route`; gastar Claude lo mínimo.
- Los GIFs son opcionales: no perder tiempo con ellos.

**Pendientes conocidos**
- La sesión de `agy` puede caducar: Batuta lo detecta (`ErrAuth`) y pasa a otra IA; hay que volver a abrir `agy` para iniciar sesión.
- Los textos de cuota agotada de cada CLI son una suposición (`usage limit`, `rate limit`, `quota`…): ajustar cuando veamos uno real.
- Coste fijo observado por llamada: claude ~20–25k tokens, agy ~10–22k.
- **GIFs con vhs**: `Wait+Screen` no sigue el scroll (si la salida ocupa más que la pantalla nunca encuentra el
  texto); usar `Sleep` fijo tras ejecutar. Los GIFs son un extra: no invertir mucho tiempo en ellos (pedido del usuario).
- En agy la cuota se agota **por modelo** (verificado: sin cuota en un modelo, `gemini-3.8-flash-low` seguía funcionando).
- Límites de agy: ventana de **5 horas** + límite **semanal**, por familia de modelo. La app muestra el % restante
  (2026-11-19: Gemini Flash ~99 % libre; Claude y Opus de agy agotados). Idea fase 4: leer ese % automáticamente.
- `disabled` acepta proveedores enteros o modelos concretos; `enabled` los reactiva desde la config personal.
  Claude, Opus y GPT-OSS de agy vienen desactivados por defecto (sin cuota en nuestro plan).

---

## 8. Cómo trabajar en el repo

```bash
mise install                    # instala Go fijado en mise.toml
go test ./...                   # tests
go build -o bin/batuta ./cmd/batuta
./bin/batuta                    # interfaz interactiva
./bin/batuta providers          # comprueba CLIs y modelos
./bin/batuta route "Planifica X" # qué IA elegiría (no gasta cuota)
./bin/batuta "Resume esto" -f doc.md
./bin/batuta "@agy:gemini-3.8-flash-low hola"
./demos/fase-1.sh               # demo completa de la fase 1
```

Requisitos: tener `claude` y/o `agy` instalados **y con sesión iniciada**.

**Probar sin gastar Claude** (su cuota es la más justa): usa `batuta route` (no gasta nada) o fuerza Gemini
con `@agy:gemini-3.8-flash-low` en las pruebas reales. Ojo con las frases de prueba: palabras como
"práctica" o "memoria" mandan la tarea a Opus.

**Convenciones**
- Código y comentarios en español; identificadores en inglés.
- Cada IA nueva = subpaquete en `internal/provider/<nombre>/` que implemente `Provider`.
- Tests de parseo con salidas reales recortadas (sin IDs sensibles).
- Nada de shell en ejecución de procesos; nada de secretos en el repo.
- Commits pequeños y descriptivos; actualizar este archivo al acabar.

---

## 9. Bitácora

- **2026-11-19** — **Fase 5**: Batuta pasa a centrarse en programar. Modo editar con foto de seguridad (git), `/diff`,
  `/deshacer`, verificación y autocorrección, router por dificultad, `/recompilar`, GoReleaser + `install.sh`. Probado de
  principio a fin con Gemini (arreglar un bug: editó, verificó con `go test`, deshizo). Descubierto que `agy --print` aborta
  si intenta ejecutar comandos (hay que decirle que solo edite). Ver ROADMAP.md.
- **2026-11-19** — Fin del primer chat de trabajo (se continúa en otro). PR #4 abierto, pendiente de visto bueno.
- **2026-11-19** — **Fase 3 mergeada (PR #3).** Fase 4 completa: modo ligero (medido: Claude 33.686 → 3.691 tokens
  por llamada), cuota real de Claude (5 h 48 %, semana 34 % al probar) con parada al 95 % y bloqueo de uso extra,
  `/uso`/`batuta uso`, caché de pasos (2ª ejecución: 0 s, 0 tokens), avisos de tareas caras. Hallazgo: `--bare`
  ignora la suscripción y exige API key → prohibido (test). Ojo: esta propia sesión de Claude Code gasta la misma cuota.
- **2026-11-19** — Fase 3 completada: pasos en paralelo (máx. 3, cancelación si uno falla), CLI `flujos/flujo/plan`,
  guía `docs/flujos.md` con ejemplos `estudiar` y `pros-contras` (validados por test), planificador tolerante a JSON
  imperfecto con un reintento, GIF. Probado con Gemini: paralelo real (2 pasos a la vez, 13 s en total).
- **2026-11-19** — **Fase 2 mergeada (PR #2).** Fase 3, primera mitad: orquestador, flujos memoria/investigar/
  programar, `/plan`, aprobación con cambio de IA, ejecutor secuencial con progreso en vivo. Probado de principio a
  fin con Gemini (memoria en 3 pasos, 134 s, 88k tokens). Lecciones: el paso "leer" exploraba todo el proyecto
  (corregido: limitarse a los adjuntos); el planificador con Flash High tardaba ~160 s (cambiado a Flash Low, 7 s).
- **2026-11-19** — Fase 2 completada: pantalla limpia al entrar, respuestas en vivo (stream-json de claude y agy),
  `/adjuntar` con explorador de carpetas y `/quitar`, GIF de la demo con vhs (solo Gemini).
- **2026-11-19** — Checkpoint aprobado con cambios: caja abajo del todo, menús `/` y `@`, tarjeta con logo.
  Hecha la memoria de conversación (sesiones por IA + contexto perdido + seguimientos + guardado, `/nueva`,
  `/reanudar`, `batuta -c`). Verificado: Opus recuerda vía `--resume`; Gemini sin sesión recibe el contexto y
  acierta. ⚠ Una prueba con la palabra "asignatura" fue a Opus (~92k tokens, mayoría caché): corregido el
  clasificador (hace falta palabra fuerte) y añadida la regla de probar con Gemini.
- **2026-11-19** — **Fase 1 aprobada y mergeada (PR #1).** Empezada la fase 2: TUI básica estilo Claude Code
  (historial en la terminal + zona fija abajo), comandos en español, modo manual/auto, cancelar con Esc.
  Probada en tmux con una llamada real a Gemini Flash. Checkpoint visual en PR borrador.
- **2026-11-19** — Nuevos tipos de tarea: **universidad** (memoria, práctica, TFG… → claude:opus, gana a los demás
  tipos y a "entrada-enorme") y **redactar** (email, informe, documento… → claude:sonnet). Palabras de universidad
  con coincidencia exacta para evitar falsos positivos ("prácticamente", "fuga de memoria").
- **2026-11-19** — Nuevo reparto optimizado: Gemini Flash (low/medium/high según tarea) para todo salvo
  planificar (claude:opus) y programar (claude:sonnet); Claude/GPT-OSS de agy desactivados; `enabled` para reactivar.
- **2026-11-19** — `disabled` acepta modelos concretos. Claude/Opus de agy desactivados en la config de Pablo.
- **2026-11-19** — Añadida la **REGLA Nº 1: nunca APIs de pago**, con bloqueo en código y
  verificación de suscripción. Añadido `batuta quota mark`.
- **2026-11-19** — **Fase 1 terminada** (rama `fase-1-router`, PR pendiente de visto bueno):
  config YAML, router por reglas con explicación, `@override`, fallback por cuota/sesión,
  memoria de cuotas, registro de uso, adjuntos, `route`/`quota`/`config`. Tests de tabla en
  todo. Probado con llamadas reales y fallback simulado (`BATUTA_SIMULATE_QUOTA`).
- **2026-11-19** — Elegido el nombre **Batuta**, aprobado el plan de ataque (PLAN.md)
  y la forma de trabajar (PR por fase + visto bueno).
- **2026-11-19** — Definida la idea, arquitectura y decisiones (Go, Bubble Tea,
  CLIs oficiales). Verificado el formato JSON de `claude` y `agy`. Implementados
  interfaz `Provider`, ejecución segura, adaptadores `claude` y `agy`, comando
  `batuta` mínimo y tests de parseo. Todo probado con llamadas reales.

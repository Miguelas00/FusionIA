# ROADMAP — qué hay hecho y por dónde seguir

> Para quien se incorpore al proyecto (tú en otro momento o tu compañero). Léelo junto con
> [CONTEXT_IA.md](CONTEXT_IA.md) (decisiones y datos verificados) y [PLAN.md](PLAN.md) (historia de las fases).
> **Regla Nº 1: nunca APIs de pago**, solo las suscripciones (Claude Pro y Google/Antigravity) con sus CLIs oficiales.

**Visión**: Batuta = un Claude Code + agy combinados y mejorados, **pensado sobre todo para programar**
(proyectos propios como LunaWindow, trabajos de programación), y también para trabajos largos (memorias, informes).

## Hecho ✅

| Fase | Qué | Dónde |
|---|---|---|
| 1 | Router por reglas, config YAML, fallback por cuota, `@ia` para forzar, bloqueo de APIs de pago | `internal/router`, `config`, `runner`, `provider/nopaid.go` |
| 2 | TUI (Bubble Tea) estilo Claude Code, memoria de conversación por IA, menús `/` y `@` | `internal/tui`, `conversation` |
| 3 | Orquestación: flujos YAML, `/plan` automático, aprobación, pasos en paralelo | `internal/orchestrator` |
| 4 | Ahorro: modo ligero, cuota real de Claude, estadísticas, caché, avisos de gasto | `internal/usage`, `cache` |
| 5 | **Programar**: modo editar, foto de seguridad con git (`/diff`, `/deshacer`), verificación y autocorrección, router por dificultad, `/recompilar`; distribución (GoReleaser + `install.sh`); exploración de `agy acp` | `internal/gitsafe`, `verify`, `tui/edit.go`, `router/level.go`, `.goreleaser.yaml`, `docs/acp.md` |

### Cómo funciona programar (fase 5)
1. En un repo git el **modo editar** viene activado (`editar: auto`); `/editar on|off` lo cambia. Sin git queda apagado.
2. Antes de cada edición se guarda una **foto** del proyecto (árbol de git con índice temporal; no toca tu índice ni tus ramas).
3. La IA edita. Después Batuta enseña los archivos cambiados (+/−) y **verifica** (`go build/vet/test`, `npm test`,
   `cargo test`, `pytest`, `make`… autodetectado o `verificar:` en la config).
4. Si falla, la IA recibe el error y lo **arregla sola** hasta `autocorregir` veces (2); el último intento sube a Sonnet si venía de Gemini.
5. `/diff` enseña el cambio, `/deshacer` vuelve a la foto (también deshace los arreglos automáticos).
6. **Reparto por dificultad** (`internal/router/level.go`): pequeño → Gemini Flash medium; normal → Flash high;
   difícil → Sonnet; enorme (refactor, migrar, arquitectura) → Opus. Todo ajustable en `rules:`.
7. `agy` en modo no interactivo **no puede pedir permiso para ejecutar comandos** (se detiene sin respuesta): por eso a
   Gemini se le dice que solo edite archivos y Batuta compila/prueba por él (`internal/provider/agy/agy.go`, `editRules`).
   Claude edita con `--permission-mode acceptEdits`. **Nunca** `--dangerously-skip-permissions`.

## Próximos pasos (por prioridad)

### A. Programar «increíble» (lo más importante)
- [ ] **Pruebas reales con Claude** del modo editar (`acceptEdits`): comprobar que edita bien en `-p` y qué pasa con sus comandos de Bash (probablemente denegados → mismo truco que agy o `--allowedTools` acotado). Solo se probó con Gemini.
- [ ] **Permitir comandos seguros a Claude** con `--allowedTools "Bash(go test:*) Bash(git diff:*)…"` para que pruebe él mismo.
- [ ] **Bucle plan → implementar → verificar → revisar** como flujo `programar` mejorado (Gemini revisa el diff para gastar menos Claude). Hoy `programar` es el flujo antiguo.
- [ ] **Revisión automática del diff** opcional (`/revisar`): una IA barata lee el diff y señala problemas antes de dar por bueno el cambio.
- [ ] **Contexto de proyecto automático**: mapa del repo (árbol + archivos clave) para que Gemini no explore a ciegas (ahorra tokens). Hoy se apoya en `CLAUDE.md`/`AGENTS.md`.
- [ ] **Vista de diff mejor** (por archivo, colapsable) y **aprobar/rechazar por archivo** (`/deshacer archivo`).
- [ ] **Checkpoints con nombre** (`/guardar`, `/volver`) y pila de deshacer persistente entre sesiones (hoy solo en memoria).
- [ ] **Autocommit opcional** tras verificar con éxito (`autocommit: true`), mensaje generado por la IA.
- [ ] **Escalado inteligente**: si Gemini falla verificaciones repetidas en la misma sesión, subir la dificultad de las siguientes tareas.
- [ ] Estimador de gasto también para el bucle de autocorrección (ahora solo se limita por intentos).
- [ ] Verificación para proyectos C++/Qt (LunaWindow): `CMakeLists.txt` no se autodetecta; definir `verificar:` o añadir detección de `*.pro`/qmake/cmake.

### B. Calidad y robustez
- [ ] Tests de la TUI para el flujo editar → informe → autocorrección (hoy cubiertos gitsafe/verify/router/config; la parte de TUI se probó a mano con tmux).
- [ ] Tests de integración con una CLI falsa (`claude`/`agy` simulados) para el bucle de autocorrección.
- [ ] Textos reales de «cuota agotada» de cada CLI (siguen siendo suposiciones).
- [ ] Sesión de `agy` caducada → mensaje guiado (hoy cae a otra IA).
- [ ] `/deshacer` con archivos binarios grandes o submódulos: revisar.

### C. Distribución (fase 5, falta publicar)
- [ ] Crear la primera release: `git tag v0.3.0 && git push --tags` (el workflow `release.yml` compila y publica). **Probar `install.sh` de verdad** tras la primera release.
- [ ] Probar GoReleaser en local (`goreleaser release --snapshot --clean`) — no está instalado aquí.
- [ ] Windows: `install.ps1` o instrucciones; macOS: notarización/Homebrew tap (opcional).

### D. Rendimiento y más IAs (futuro)
- [ ] **`agy acp`**: respuestas ~10× más rápidas con Gemini (3 s frente a 25 s) con un proceso persistente. Ver `docs/acp.md` (medido, no implementado).
- [ ] Cuota de agy: su CLI no la informa; revisar si la expone algún día.
- [ ] Nuevas IAs **solo si hay suscripción**: ❌ Codex (sin ChatGPT), ❌ Ollama (el PC no soporta modelos locales), ❌ Gemini CLI (probado, no funciona). Cada adaptador debe pasar `nopaid.go`.

### E. Trabajos largos (fases 3–4, ya funcionan)
- [ ] Más flujos de ejemplo (`docs/flujos.md`): estudiar, TFG, revisión de código, documentación.
- [ ] Reanudar un plan interrumpido desde el paso que falló (hoy la caché evita repetir pasos hechos).

## Cómo continuar sin perderse
```bash
mise install && go build -o bin/batuta ./cmd/batuta && go test ./...
ln -sfn "$PWD/bin/batuta" ~/.local/bin/batuta     # para escribir `batuta` en cualquier sitio
batuta   # dentro de la TUI: /recompilar tras tocar el código (reinicia con la versión nueva)
```
- Probar sin gastar Claude: `@agy:gemini-3.8-flash-low …` y `batuta route "…"`.
- Para probar el modo editar sin riesgo, usa una carpeta de prueba con `git init` (ver tests de `internal/gitsafe`).
- Trabajo por fases: rama + PR por fase, visto bueno antes de seguir; al acabar, actualiza `CONTEXT_IA.md` (estado + bitácora) y este archivo.

# Exploración de `agy acp` (2026-11-19)

`agy acp` arranca un servidor **Agent Client Protocol** (JSON-RPC por stdin/stdout, un mensaje por línea).
Probado con `gemini-3.8-flash-high`, agy 1.5.12, dos prompts seguidos en la misma sesión:

| | `agy --print` (actual) | `agy acp` (proceso persistente) |
|---|---|---|
| Arranque | cada llamada | una vez (`initialize` 0,1 s) |
| Latencia por mensaje | ~25 s (flash-low) | **~2–3 s** |
| Tokens por mensaje | ~10k | 1.º: 9,2k · 2.º: 9,4k, pero **7,2k eran caché** (solo 2,1k nuevos) |

Flujo: `initialize` → `session/new {cwd, mcpServers:[]}` → `session/prompt {sessionId, prompt:[{type:text,text}]}`.
La respuesta llega en notificaciones `session/update` (`agent_message_chunk`, `usage_update`…) y el
`result` final trae `stopReason` y `usage`. Soporta `session/load`/`resume`, modelos (`availableModels`) y modos.

**Conclusión**: el ahorro en tokens es pequeño (ya hay caché), pero la **latencia baja ~10×**. Implementarlo
exige mantener un proceso vivo por conversación, gestionar permisos de herramientas (`session/request_permission`),
cancelación y reinicios. **No se implementa en la fase 5**; queda como mejora futura de la TUI (respuestas casi instantáneas
con Gemini). Prueba reproducible: ver el script descrito arriba (cuatro mensajes JSON-RPC).

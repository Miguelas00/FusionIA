# Demo de la fase 3: /plan, aprobación del flujo memoria (cambiar IA) y un flujo
# con pasos en paralelo (docs/ejemplos/pros-contras.yaml). Solo usa Gemini.
# Grabar (desde la raíz del repo, con bin/batuta compilado):
#   mise exec vhs@0.12.1 ttyd@1.7.7 -- vhs demos/fase-3.tape
# Nota: `Wait+Screen` de vhs no sigue el scroll: si la salida ocupa más que la
# pantalla, nunca encuentra el texto. Por eso tras ejecutar se usa un Sleep fijo.
Output demos/fase-3.gif

Set Shell bash
Set FontSize 14
Set Width 1300
Set Height 860
Set Padding 16
Set Theme "Catppuccin Mocha"
Set TypingSpeed 40ms
Set Framerate 15

Hide
Type "export BATUTA_STATE_DIR=$(mktemp -d) XDG_CONFIG_HOME=$(mktemp -d) PS1='$ ' && mkdir -p $XDG_CONFIG_HOME/batuta/flujos && cp docs/ejemplos/*.yaml $XDG_CONFIG_HOME/batuta/flujos/ && clear"
Enter
Show

Type "./bin/batuta"
Enter
Sleep 2s

# 1. Plan automático (Gemini Flash Low, ~7 s)
Type "/plan Lee mi código de la práctica 4 y hazme la memoria siguiendo el enunciado"
Sleep 500ms
Enter
Wait+Screen@60s /Gasto:/
Sleep 3s
Escape
Sleep 800ms

# 2. Flujo memoria: revisar el plan y cambiar la IA del paso 2 (el gasto se actualiza)
Type "/flujo memoria Haz la memoria de la práctica 3 de Redes"
Sleep 500ms
Enter
Wait+Screen@20s /Gasto:/
Sleep 2.5s
Down
Sleep 600ms
Type "e"
Sleep 3s
Type "e"
Sleep 500ms
Right
Sleep 800ms
Right
Sleep 800ms
Right
Sleep 2.5s
Escape
Sleep 800ms

# 3. Flujo con pasos en paralelo, ejecutado de verdad (~15 s)
Type "/flujo pros-contras el teletrabajo"
Sleep 500ms
Enter
Wait+Screen@20s /Gasto:/
Sleep 2s
Enter
Sleep 30s

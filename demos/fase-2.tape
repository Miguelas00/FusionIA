# Demo de la fase 2: interfaz, menús, respuesta en vivo, memoria y adjuntos.
# Grabar (desde la raíz del repo, con el binario compilado en bin/batuta):
#   mise exec vhs@0.12.1 ttyd@1.7.7 -- vhs demos/fase-2.tape
# Solo usa Gemini Flash (cuota de sobra), nunca Claude.
Output demos/fase-2.gif

Set Shell bash
Set FontSize 15
Set Width 1280
Set Height 820
Set Padding 16
Set Theme "Catppuccin Mocha"
Set TypingSpeed 45ms
Set Framerate 15

Hide
Type "export BATUTA_STATE_DIR=$(mktemp -d) PS1='$ ' && clear"
Enter
Show

Type "batuta"
Sleep 400ms
Hide
Backspace 6
Type "./bin/batuta"
Enter
Show
Sleep 2.5s

# Menú de comandos
Type "/"
Sleep 1.8s
Down
Sleep 500ms
Down
Sleep 900ms
Escape
Sleep 500ms

# Elegir IA con @
Type "@flash-l"
Sleep 1.5s
Tab
Sleep 500ms
Type "Dame 5 ideas cortas para el título de una memoria sobre redes de computadores"
Sleep 600ms
Enter
Wait+Screen@60s /1 intercambio/
Sleep 2.5s

# Memoria: seguimiento sin repetir el contexto
Type "¿Cuál de las 5 elegirías y por qué? Una frase"
Sleep 500ms
Enter
Wait+Screen@60s /2 intercambios/
Sleep 2.5s

# Adjuntar un archivo
Type "/adjuntar RE"
Sleep 1.5s
Enter
Sleep 1.5s
Type "/uso"
Enter
Sleep 2.5s

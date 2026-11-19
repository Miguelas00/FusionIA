#!/usr/bin/env bash
# Demo fase 1: router + fallback por cuota. Usa un estado temporal para no
# tocar tu estado real de cuotas. Gasta muy poca cuota (2 preguntas cortas).
set -euo pipefail
cd "$(dirname "$0")/.."
if command -v go >/dev/null; then go build -o bin/batuta ./cmd/batuta; else mise exec -- go build -o bin/batuta ./cmd/batuta; fi
export BATUTA_STATE_DIR="$(mktemp -d)"
trap 'rm -rf "$BATUTA_STATE_DIR"' EXIT

step() { printf '\n\033[1;36m▶ %s\033[0m\n' "$*"; }

step "1. Qué IA elegiría el router (no gasta cuota)"
for p in "Resume este documento en 5 puntos" \
         "Planifica cómo migrar la base de datos a Postgres" \
         "Implementa la función parseConfig y añade tests" \
         "Revisa este código y dime qué mejorarías" \
         "¿Capital de Francia?" \
         "@agy:gemini-3.8-flash-low resume esto"; do
  echo "· $p"; ./bin/batuta route "$p" | sed 's/^/    /'
done

step "2. Llamada real (pregunta corta → claude:haiku)"
./bin/batuta "¿Capital de Francia? Responde en una palabra"

step "3. Claude sin cuota (simulado) → salta solo a la siguiente IA"
BATUTA_SIMULATE_QUOTA=claude ./bin/batuta "¿Capital de Italia? Responde en una palabra"

step "4. Batuta recuerda la cuota agotada"
./bin/batuta quota
./bin/batuta route "¿Capital de España?"

step "5. Configuración efectiva"
./bin/batuta config

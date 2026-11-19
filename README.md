# FusionIA

Orquestador de terminal que combina varias IAs (Claude Code, Antigravity y más)
**usando tus suscripciones**, no APIs: cada tarea va a la IA que mejor y más
barato la hace, de forma automática, y siempre puedes forzar la elección.

> Estado: en desarrollo temprano (fase 1). Ver [CONTEXT_IA.md](CONTEXT_IA.md).

## Requisitos
- [mise](https://mise.jdx.dev) (instala la versión de Go del proyecto)
- `claude` (Claude Code) y/o `agy` (Antigravity) instalados y con sesión iniciada

## Uso
```bash
mise install
go build -o bin/fusion ./cmd/fusion
./bin/fusion providers
./bin/fusion -p "Resume este repo" -provider agy -model gemini-3.8-flash-low
```

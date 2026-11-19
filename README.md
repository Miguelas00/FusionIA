# Batuta

**⛔ REGLA Nº 1: NUNCA usar APIs de pago.** Solo las suscripciones que tenemos, vía sus CLIs oficiales. Ver CONTEXT_IA.md.

Orquestador de terminal que dirige varias IAs (Claude Code, Antigravity y más)
**usando tus suscripciones**, no APIs: cada tarea va a la IA que mejor y más
barato la hace, de forma automática, y siempre puedes forzar la elección.

> Estado: fase 2 (interfaz de terminal con memoria). Ver [PLAN.md](PLAN.md) y [CONTEXT_IA.md](CONTEXT_IA.md).

![Demo de Batuta](demos/fase-2.gif) Ver [PLAN.md](PLAN.md) y [CONTEXT_IA.md](CONTEXT_IA.md).

## Requisitos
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

Las reglas se cambian con `batuta config init` (crea `~/.config/batuta/config.yaml`)
o con `.batuta/config.yaml` dentro de un proyecto.

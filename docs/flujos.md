# Crear tus propios flujos

Un **flujo** es una receta de varios pasos que Batuta reparte entre las IAs. Batuta trae tres
(`memoria`, `investigar` y `programar`), pero puedes crear los tuyos con un archivo YAML.

> ⛔ Los flujos solo usan vuestras suscripciones (Claude, Antigravity). Nunca APIs de pago.

## Dónde guardarlos

| Carpeta | Para qué |
|---|---|
| `~/.config/batuta/flujos/*.yaml` | Tus flujos, disponibles en cualquier carpeta |
| `.batuta/flujos/*.yaml` (dentro de un proyecto) | Flujos solo para ese proyecto |

Si un flujo tuyo se llama igual que uno incluido (por ejemplo `memoria`), **sustituye al incluido**. Así
puedes ajustar el de memorias a tu gusto.

Para comprobar que Batuta lo ve:

```bash
batuta flujos                                             # debe aparecer en la lista
batuta flujo estudiar -f apuntes.pdf -dry-run "Tema 3"    # enseña el plan sin gastar nada
```

## Cómo se escribe

```yaml
name: estudiar                     # nombre para /flujo estudiar …
description: Estudiar un tema · resumen y preguntas tipo test a la vez (solo Gemini)
steps:
  - id: resumen                    # identificador corto, único
    title: Resumen del tema        # lo que verás en pantalla
    kind: read                     # tipo de tarea (ver tabla): decide qué IA lo hace
    use: [agy:gemini-3.8-flash-high]   # opcional: fuerza IA(s) concretas para este paso
    files: true                    # recibe los archivos adjuntos (/adjuntar o -f)
    show: true                     # su resultado se enseña completo al terminar
    prompt: |
      Resume los apuntes adjuntos sobre «{{peticion}}» para estudiar: ideas clave,
      definiciones y fórmulas, en el orden en que conviene aprenderlas.

  - id: preguntas
    title: Preguntas tipo test
    kind: read
    use: [agy:gemini-3.8-flash-high]
    files: true
    show: true
    prompt: |
      Con los apuntes adjuntos sobre «{{peticion}}», escribe 10 preguntas tipo test
      (4 opciones, una correcta) y al final las soluciones explicadas.
```

`resumen` y `preguntas` **no dependen el uno del otro**, así que Batuta los lanza **a la vez**.

### Campos de cada paso

| Campo | Obligatorio | Qué hace |
|---|---|---|
| `id` | sí | Identificador único del paso |
| `title` | no | Nombre que se ve en pantalla (por defecto, el `id`) |
| `kind` | sí | Tipo de tarea; con tus reglas decide la IA (ver abajo) |
| `prompt` | sí | Lo que debe hacer. `{{peticion}}` se sustituye por lo que pidas |
| `use` | no | IAs preferidas, en orden (si se agotan, sigue la cadena normal) |
| `needs` | no | Pasos cuyo resultado necesita: `[resumen]`. Los recibe dentro de su prompt |
| `files` | no | `true` si debe leer los adjuntos. Los demás pasos **no** los reciben (ahorro) |
| `edits` | no | `true` si puede **modificar archivos** del proyecto. Se marca con ✎ en el plan |
| `show` | no | `true` para enseñar su resultado al final (si ninguno lo tiene, se enseña el último) |

### Tipos de tarea (`kind`) y quién los hace por defecto

| `kind` | Para qué | IA por defecto |
|---|---|---|
| `read` | leer, resumir, analizar, investigar | Gemini Flash (cuota de sobra) |
| `simple` | tareas cortas | Gemini Flash Low |
| `review` | revisar un resultado | Gemini Flash High |
| `write` | redactar textos, emails, informes | Claude Sonnet |
| `code` | programar | Claude Sonnet |
| `plan` | diseñar una solución | Claude Opus (caro) |
| `academic` | memorias y prácticas de la universidad | Claude Opus (caro) |

Estas asignaciones salen de tus reglas (`batuta config`), así que si las cambias, cambian también aquí.

## Consejos para gastar poco

- **Que lea el barato.** El primer paso (`read`, con Gemini) debe extraer todo lo que necesitan los
  siguientes, y los pasos caros (Opus) trabajan con ese resumen (`needs`) sin `files`.
- **Pocos pasos.** Cada paso es una llamada con un coste fijo (unos 10.000 tokens en Gemini y unos 20.000 en Claude).
- **En paralelo cuando se pueda.** Los pasos sin `needs` entre sí van a la vez y terminan antes.
- **Antes de gastar, prueba con `-dry-run`** para ver el plan y el gasto previsto.
- En la interfaz, en la pantalla del plan, puedes cambiar la IA de cualquier paso con ←→ antes de ejecutar.

## Dónde quedan los resultados

Cada ejecución crea `.batuta/runs/<fecha>-<título>/` en la carpeta donde estés, con:

- `plan.md`: el plan que se ejecutó.
- `01-<paso>.md`, `02-<paso>.md`, …: el resultado de cada paso.

## Ejemplos listos para copiar

- [`docs/ejemplos/estudiar.yaml`](ejemplos/estudiar.yaml): el de arriba (resumen + preguntas tipo test).
- [`docs/ejemplos/pros-contras.yaml`](ejemplos/pros-contras.yaml): ventajas e inconvenientes **en paralelo** y
  una conclusión que usa los dos (`needs: [ventajas, inconvenientes]`). Solo Gemini, unos 15 s.



```bash
mkdir -p ~/.config/batuta/flujos
cp docs/ejemplos/estudiar.yaml ~/.config/batuta/flujos/
batuta flujo estudiar -f tema3.pdf -y "Tema 3: protocolos de enrutamiento"
```

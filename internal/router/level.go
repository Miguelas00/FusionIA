package router

import (
	"strings"
)

// Level es la dificultad estimada de una tarea de programación. Sirve para no
// gastar Claude en cambios pequeños: lo pequeño y lo normal va a Gemini Flash,
// lo difícil a Sonnet y lo enorme (rediseños, refactors grandes) a Opus.
type Level string

const (
	LevelSmall  Level = "small"  // typo, renombrar, cambiar un texto o un color
	LevelNormal Level = "normal" // cambio corriente: función, bug, test, pantalla
	LevelHard   Level = "hard"   // varios archivos, depuración rara, concurrencia, rendimiento
	LevelHuge   Level = "huge"   // rediseño, refactor grande, migración, arquitectura
)

// LevelLabel: nombre en español.
var LevelLabel = map[Level]string{
	LevelSmall: "pequeño", LevelNormal: "normal", LevelHard: "difícil", LevelHuge: "enorme",
}

var (
	smallStems = []string{"typo", "renombr", "rename", "comentari", "comment", "formate", "ortograf",
		"color", "texto", "mensaje", "etiqueta", "label", "import", "log", "borra", "elimina", "quita", "delete"}
	hardStems = []string{"concurren", "race", "deadlock", "rendimient", "performance", "optimiz", "memoria",
		"leak", "fuga", "segfault", "seguridad", "security", "intermitent", "flaky", "heisenbug", "async",
		"varios", "todos", "todo", "proyecto", "completo", "entero", "toda"}
	hugeStems = []string{"refactor", "rediseni", "rewrite", "reescrib", "reescrit", "migr",
		"arquitectur", "architect", "desde", "cero", "scratch", "framework", "monorepo"}
)

// ClassifyLevel estima la dificultad de una tarea de código. Es una heurística
// barata (sin llamar a ninguna IA): palabras clave + tamaño de la entrada.
func ClassifyLevel(prompt string, inputTokens int) Level {
	words := tokenize(prompt)
	count := func(stems []string) int {
		n := 0
		for _, w := range words {
			for _, s := range stems {
				if strings.HasPrefix(w, strings.NewReplacer("ñ", "n").Replace(s)) {
					n++
					break
				}
			}
		}
		return n
	}
	huge, hard, small := count(hugeStems), count(hardStems), count(smallStems)
	switch {
	// "desde cero" y "refactor/migrar/arquitectura": lo enorme.
	case huge >= 2 || hasAny(words, "refactor", "refactoriza", "refactorizar", "arquitectura", "migrar", "migra", "rediseña", "rediseno"):
		return LevelHuge
	case inputTokens >= 60000 || hard >= 2:
		return LevelHard
	case hard == 1 && len(words) > 25:
		return LevelHard
	case small >= 1 && hard == 0 && len(words) <= 25:
		return LevelSmall
	}
	return LevelNormal
}

func hasAny(words []string, targets ...string) bool {
	for _, w := range words {
		for _, t := range targets {
			if w == t {
				return true
			}
		}
	}
	return false
}

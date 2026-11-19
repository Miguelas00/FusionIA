package router

import (
	"strings"
	"unicode"
)

// Kind es el tipo de tarea detectado.
type Kind string

const (
	KindRead    Kind = "read"    // leer, resumir, extraer
	KindPlan    Kind = "plan"    // planificar, diseñar, arquitectura
	KindCode    Kind = "code"    // programar, depurar, tests
	KindReview  Kind = "review"  // revisar, auditar, evaluar
	KindSimple  Kind = "simple"  // traducir, formatear, preguntas cortas
	KindGeneral Kind = "general" // nada claro
)

// KindLabel es el nombre en español para mostrar al usuario.
var KindLabel = map[Kind]string{
	KindRead: "leer/resumir", KindPlan: "planificar", KindCode: "programar",
	KindReview: "revisar", KindSimple: "simple", KindGeneral: "general",
}

// stems: raíces de palabra (sin tildes) que delatan cada tipo de tarea.
// Una palabra encaja si EMPIEZA por la raíz.
var stems = map[Kind][]string{
	KindRead: {"resum", "sintetiz", "lee", "leer", "lea", "extrae", "extraer", "summar",
		"read", "tldr", "esquematiz"},
	KindPlan: {"planific", "plan", "disen", "arquitectur", "estrategi", "roadmap",
		"organiz", "design", "architect", "propon"},
	KindCode: {"codigo", "code", "coding", "program", "implement", "funcion", "function",
		"bug", "refactor", "test", "compil", "script", "debug", "depur", "fix", "arregl",
		"endpoint", "api", "clase", "metodo"},
	KindReview: {"revis", "review", "audit", "critic", "evalu", "comprueb", "valida"},
	KindSimple: {"tradu", "translat", "formate", "clasific", "classif", "ortograf",
		"convierte", "convert"},
}

// shortPrompt: por debajo de estas palabras y sin tipo claro → simple.
const shortPrompt = 12

// Classify detecta el tipo de tarea por palabras clave. Gana el tipo con más
// coincidencias; si empatan, el que aparece antes en el texto (normalmente
// el verbo principal va primero: "Revisa este código" → revisar).
func Classify(prompt string) (Kind, []string) {
	words := tokenize(prompt)
	type score struct {
		n     int
		first int
		hits  []string
	}
	scores := map[Kind]*score{}
	for i, w := range words {
		for kind, list := range stems {
			for _, st := range list {
				if strings.HasPrefix(w, st) {
					s := scores[kind]
					if s == nil {
						s = &score{first: i}
						scores[kind] = s
					}
					s.n++
					s.hits = append(s.hits, w)
					break
				}
			}
		}
	}
	best, bestS := KindGeneral, (*score)(nil)
	for _, kind := range []Kind{KindPlan, KindCode, KindReview, KindRead, KindSimple} {
		s := scores[kind]
		if s == nil {
			continue
		}
		if bestS == nil || s.n > bestS.n || (s.n == bestS.n && s.first < bestS.first) {
			best, bestS = kind, s
		}
	}
	if bestS == nil {
		if len(words) <= shortPrompt {
			return KindSimple, nil
		}
		return KindGeneral, nil
	}
	return best, bestS.hits
}

// tokenize: minúsculas, sin tildes, solo letras/números.
func tokenize(s string) []string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n").Replace(s)
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// EstimateTokens aproxima tokens a partir de bytes (~4 bytes por token).
func EstimateTokens(bytes int64) int { return int((bytes + 3) / 4) }

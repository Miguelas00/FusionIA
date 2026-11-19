package router

import (
	"slices"
	"strings"
	"unicode"
)

// Kind es el tipo de tarea detectado.
type Kind string

const (
	KindRead     Kind = "read"     // leer, resumir, extraer
	KindPlan     Kind = "plan"     // planificar, diseñar, arquitectura
	KindCode     Kind = "code"     // programar, depurar, tests
	KindReview   Kind = "review"   // revisar, auditar, evaluar
	KindSimple   Kind = "simple"   // traducir, formatear, preguntas cortas
	KindWrite    Kind = "write"    // redactar: emails, informes, documentos
	KindAcademic Kind = "academic" // universidad: prácticas, memorias, TFG
	KindGeneral  Kind = "general"  // nada claro
)

// KindLabel es el nombre en español para mostrar al usuario.
var KindLabel = map[Kind]string{
	KindRead: "leer/resumir", KindPlan: "planificar", KindCode: "programar",
	KindReview: "revisar", KindSimple: "simple", KindGeneral: "general",
	KindWrite: "redactar", KindAcademic: "universidad (prácticas/memorias)",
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
		"endpoint", "api", "clase", "metodo", "fuga", "leak", "ram", "segfault",
		"migr", "sql", "docker", "despleg", "deploy", "git", "servidor", "backend", "frontend"},
	KindReview: {"revis", "review", "audit", "critic", "evalu", "comprueb", "valida"},
	KindSimple: {"tradu", "translat", "formate", "clasific", "classif", "ortograf",
		"convierte", "convert"},
	KindWrite: {"escrib", "redact", "redacc", "documento", "informe", "email", "mail",
		"correo", "carta", "articulo", "propuesta", "write", "draft"},
}

// exactWords: palabras que solo cuentan si coinciden ENTERAS (para evitar
// falsos positivos: "prácticamente" no es una práctica).
var exactWords = map[Kind][]string{
	KindAcademic: {"memoria", "memorias", "practica", "practicas", "tfg", "tfm",
		"enunciado", "rubrica", "entregable"},
}

// academicContext: palabras de universidad que SUMAN pero no bastan solas
// ("mi asignatura favorita es Redes" no es una práctica que redactar con Opus).
var academicContext = []string{"universidad", "uni", "facultad", "asignatura",
	"profesor", "profesora", "laboratorio", "asignaturas", "profe"}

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
	hit := func(kind Kind, i int, w string) {
		s := scores[kind]
		if s == nil {
			s = &score{first: i}
			scores[kind] = s
		}
		s.n++
		s.hits = append(s.hits, w)
	}
	strongAcademic := false
	for i, w := range words {
		if slices.Contains(exactWords[KindAcademic], w) {
			strongAcademic = true
		}
		if slices.Contains(academicContext, w) {
			hit(KindAcademic, i, w)
		}
		for kind, list := range exactWords {
			if slices.Contains(list, w) {
				hit(kind, i, w)
			}
		}
		for kind, list := range stems {
			for _, st := range list {
				if strings.HasPrefix(w, st) {
					hit(kind, i, w)
					break
				}
			}
		}
	}
	// Universidad gana si hay una palabra fuerte (práctica, memoria, TFG…) y
	// tiene al menos tantas coincidencias como cualquier otro tipo:
	// "Implementa la práctica 3" → universidad (Opus).
	if !strongAcademic {
		delete(scores, KindAcademic) // sin práctica/memoria/TFG… no es tarea de universidad
	}
	if a := scores[KindAcademic]; a != nil {
		top := true
		for k, s := range scores {
			if k != KindAcademic && s.n > a.n {
				top = false
			}
		}
		if top {
			return KindAcademic, a.hits
		}
	}
	best, bestS := KindGeneral, (*score)(nil)
	for _, kind := range []Kind{KindPlan, KindCode, KindWrite, KindReview, KindRead, KindSimple} {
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

package router

import "testing"

func TestClassifyLevel(t *testing.T) {
	casos := []struct {
		prompt string
		tokens int
		want   Level
	}{
		{"Corrige el typo del comentario", 10, LevelSmall},
		{"Renombra la variable foo a bar", 10, LevelSmall},
		{"Implementa el endpoint de usuarios", 10, LevelNormal},
		{"Añade un test para la función de parseo", 10, LevelNormal},
		{"Depura la condición de carrera: es un race intermitente", 10, LevelHard},
		{"Revisa el rendimiento y optimiza la memoria", 10, LevelHard},
		{"Refactoriza el módulo de pagos", 10, LevelHuge},
		{"Migra la base de datos a Postgres", 10, LevelHuge},
		{"Reescribe esto desde cero", 10, LevelHuge},
		{"Arregla este bug", 90000, LevelHard}, // entrada enorme
	}
	for _, c := range casos {
		if got := ClassifyLevel(c.prompt, c.tokens); got != c.want {
			t.Errorf("%q → %s, quería %s", c.prompt, got, c.want)
		}
	}
}

package router

import (
	"strings"
	"testing"
	"time"

	"github.com/Miguelas00/FusionIA/internal/config"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		prompt string
		want   Kind
	}{
		{"Resume este documento en 5 puntos", KindRead},
		{"Léete la documentación de la API y extrae los endpoints importantes", KindRead},
		{"Planifica cómo implementar el login con OAuth", KindPlan},
		{"Diseña la arquitectura del backend", KindPlan},
		{"Implementa la función parseConfig y añade tests", KindCode},
		{"Arregla el bug del login que falla al refrescar el token", KindCode},
		{"Revisa este código y dime qué mejorarías", KindReview},
		{"Traduce al inglés: hola mundo", KindSimple},
		{"¿Qué hora es en Tokio?", KindSimple},
		{"Haz la memoria de la práctica 2 de Redes", KindAcademic},
		{"Redacta la memoria del TFG sobre visión artificial", KindAcademic},
		{"Implementa la práctica 3 en Java siguiendo el enunciado", KindAcademic},
		{"Escribe un documento explicando el proyecto", KindWrite},
		{"Hazme un email para el cliente", KindWrite},
		{"Redacta un informe sobre las ventas del trimestre", KindWrite},
		{"Arregla la fuga de memoria del servidor", KindCode},
		{"Recuerda este dato: mi asignatura favorita es Redes. Responde solo OK", KindSimple},
		{"Redacta la memoria de la práctica para el profesor de la asignatura", KindAcademic},
		{"Migra la base de datos a Postgres", KindCode},
		{"Prácticamente todo falla en el login, arregla el bug", KindCode},
		{"Cuéntame la historia de Roma desde su fundación hasta la caída del imperio de occidente con detalle", KindGeneral},
	}
	for _, c := range cases {
		if got, kw := Classify(c.prompt); got != c.want {
			t.Errorf("Classify(%q) = %s %v; quiero %s", c.prompt, got, kw, c.want)
		}
	}
}

func TestParseOverride(t *testing.T) {
	cases := []struct {
		in, prov, model, rest string
	}{
		{"@claude hola", "claude", "", "hola"},
		{"@agy:gemini-3.8-flash-low resume esto", "agy", "gemini-3.8-flash-low", "resume esto"},
		{"  @claude:opus   planifica", "claude", "opus", "planifica"},
		{"escribe a pepe@correo.com", "", "", "escribe a pepe@correo.com"},
		{"@ hola", "", "", "@ hola"},
	}
	for _, c := range cases {
		tgt, rest := ParseOverride(c.in)
		gotP, gotM := "", ""
		if tgt != nil {
			gotP, gotM = tgt.Provider, tgt.Model
		}
		if gotP != c.prov || gotM != c.model || rest != c.rest {
			t.Errorf("ParseOverride(%q) = %q,%q,%q", c.in, gotP, gotM, rest)
		}
	}
}

type fakeQuota map[string]bool

func (f fakeQuota) ExhaustedUntil(t config.Target) (time.Time, bool) {
	if f[t.String()] || f[t.Provider] {
		return time.Now().Add(time.Hour), true
	}
	return time.Time{}, false
}

func newRouter(t *testing.T, q fakeQuota, installed map[string]bool, extra string) *Router {
	t.Helper()
	cfg, err := config.Parse(config.DefaultsYAML())
	if err != nil {
		t.Fatal(err)
	}
	if extra != "" {
		over, err := config.Parse([]byte(extra))
		if err != nil {
			t.Fatal(err)
		}
		cfg = config.Merge(cfg, over)
	}
	if installed == nil {
		installed = map[string]bool{"claude": true, "agy": true}
	}
	return &Router{Cfg: cfg, Quota: q, Installed: installed}
}

func TestRoute(t *testing.T) {
	cases := []struct {
		name      string
		in        Input
		quota     fakeQuota
		installed map[string]bool
		extra     string
		first     string
		rule      string
	}{
		{name: "planificar → opus", in: Input{Prompt: "Planifica la migración a Postgres"}, first: "claude:opus", rule: "planificar"},
		{name: "resumir → gemini", in: Input{Prompt: "Resume este informe"}, first: "agy:gemini-3.8-flash-medium", rule: "leer-resumir"},
		{name: "corta → gemini low", in: Input{Prompt: "¿Capital de Francia?"}, first: "agy:gemini-3.8-flash-low", rule: "tarea-simple"},
		{name: "entrada enorme gana a todo", in: Input{Prompt: "Planifica a partir de esto", FileBytes: 1 << 20}, first: "agy:gemini-3.8-flash-high", rule: "entrada-enorme"},
		{name: "claude sin cuota → gemini high", in: Input{Prompt: "Implementa el endpoint de usuarios"}, quota: fakeQuota{"claude": true}, first: "agy:gemini-3.8-flash-high", rule: "programar-normal"},
		{name: "general → gemini medium", in: Input{Prompt: "Cuéntame la historia de Roma desde su fundación hasta la caída del imperio de occidente con detalle"}, first: "agy:gemini-3.8-flash-medium", rule: "por defecto"},
		{name: "programar normal → gemini", in: Input{Prompt: "Implementa el endpoint de usuarios"}, first: "agy:gemini-3.8-flash-high", rule: "programar-normal"},
		{name: "programar pequeño → gemini medium", in: Input{Prompt: "Arregla el typo del comentario de la función"}, first: "agy:gemini-3.8-flash-medium", rule: "programar-pequeno"},
		{name: "programar difícil → sonnet", in: Input{Prompt: "Depura la condición de carrera: es un race intermitente en el servidor"}, first: "claude:sonnet", rule: "programar-dificil"},
		{name: "programar enorme → opus", in: Input{Prompt: "Refactoriza toda la arquitectura del backend"}, first: "claude:opus", rule: "programar-enorme"},
		{name: "agy no instalado", in: Input{Prompt: "Resume este informe"}, installed: map[string]bool{"claude": true, "agy": false}, first: "claude:haiku", rule: "leer-resumir"},
		{name: "agy desactivado", in: Input{Prompt: "Resume este informe"}, extra: "disabled: [agy]", first: "claude:haiku", rule: "leer-resumir"},
		{name: "modelo concreto desactivado", in: Input{Prompt: "Implementa X"}, quota: fakeQuota{"claude": true}, extra: "disabled: [agy:gemini-3.8-flash-high]", first: "agy:gemini-3.8-flash-medium", rule: "programar-normal"},
		{name: "memoria universidad → opus", in: Input{Prompt: "Haz la memoria de la práctica de Redes"}, first: "claude:opus", rule: "universidad"},
		{name: "memoria universidad con mucho material → opus igualmente", in: Input{Prompt: "Haz la memoria de la práctica", FileBytes: 1 << 20}, first: "claude:opus", rule: "universidad"},
		{name: "email → sonnet", in: Input{Prompt: "Hazme un email para el cliente"}, first: "claude:sonnet", rule: "redactar"},
		{name: "memoria sin cuota claude → gemini high", in: Input{Prompt: "Haz la memoria de la práctica"}, quota: fakeQuota{"claude": true}, first: "agy:gemini-3.8-flash-high", rule: "universidad"},
		{name: "regla del usuario manda", in: Input{Prompt: "Implementa X"}, extra: "rules: [{name: mia, when: {kind: [code]}, use: [claude:opus]}]", first: "claude:opus", rule: "mia"},
		{name: "forzado", in: Input{Prompt: "Resume", Forced: &config.Target{Provider: "claude", Model: "opus"}}, first: "claude:opus", rule: "forzado"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRouter(t, c.quota, c.installed, c.extra)
			d, err := r.Route(c.in)
			if err != nil {
				t.Fatal(err)
			}
			if d.Chain[0].String() != c.first || d.Rule != c.rule {
				t.Fatalf("primero=%s regla=%s; quiero %s / %s\n%s", d.Chain[0], d.Rule, c.first, c.rule, d.Explain())
			}
		})
	}
}

func TestRouteAllExhaustedStillTries(t *testing.T) {
	r := newRouter(t, fakeQuota{"claude": true, "agy": true}, nil, "")
	d, err := r.Route(Input{Prompt: "Implementa X"})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Chain) == 0 || !strings.Contains(d.Explain(), "sin cuota") {
		t.Fatalf("debería intentar igualmente y explicarlo:\n%s", d.Explain())
	}
}

func TestRouteForcedUnknown(t *testing.T) {
	r := newRouter(t, nil, nil, "")
	if _, err := r.Route(Input{Prompt: "x", Forced: &config.Target{Provider: "openai"}}); err == nil {
		t.Error("esperaba error con proveedor desconocido")
	}
}

func TestDefaultsNeverUseAgyWithoutQuota(t *testing.T) {
	r := newRouter(t, nil, nil, "")
	for _, p := range []string{"Planifica X", "Implementa X", "Resume X", "Revisa X", "hola", "Cuéntame algo largo sobre muchas cosas distintas que se me ocurren ahora mismo"} {
		d, err := r.Route(Input{Prompt: p})
		if err != nil {
			t.Fatal(err)
		}
		for _, tg := range d.Chain {
			if tg.Provider == "agy" && !strings.HasPrefix(tg.Model, "gemini-") {
				t.Errorf("%q usaría %s (sin cuota en nuestro plan)", p, tg)
			}
		}
	}
}

func TestRoutePreferFollowUp(t *testing.T) {
	r := newRouter(t, nil, nil, "")
	opus := &config.Target{Provider: "claude", Model: "opus"}
	d, _ := r.Route(Input{Prompt: "hazlo más corto", Prefer: opus})
	if d.Chain[0] != *opus || d.Rule != "seguir conversación" {
		t.Fatalf("un seguimiento debería seguir con la misma IA:\n%s", d.Explain())
	}
	d, _ = r.Route(Input{Prompt: "Resume este informe", Prefer: opus})
	if d.Chain[0] == *opus {
		t.Fatal("si el mensaje tiene un tipo claro, manda la regla, no la conversación")
	}
	d, _ = r.Route(Input{Prompt: "hazlo más corto", Prefer: &config.Target{Provider: "agy", Model: "claude-opus-4-6-thinking"}})
	if d.Chain[0].Model == "claude-opus-4-6-thinking" {
		t.Fatal("la preferencia no puede saltarse los desactivados")
	}
}

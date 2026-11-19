package conversation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextForOnlyMissedTurns(t *testing.T) {
	c := New("/tmp/x")
	c.AddExchange("Haz el plan de la práctica", "Plan: 1, 2, 3", "claude:opus", "claude", "s-claude", 100)
	if got := c.ContextFor("claude"); got != "" {
		t.Fatalf("claude ya lo ha visto todo, no necesita contexto: %q", got)
	}
	ctx := c.ContextFor("agy")
	if !strings.Contains(ctx, "Usuario: Haz el plan") || !strings.Contains(ctx, "Asistente (claude:opus): Plan: 1, 2, 3") {
		t.Fatalf("agy debería recibir lo que se perdió:\n%s", ctx)
	}
	c.AddExchange("Resúmelo", "Resumen corto", "agy:gemini-3.8-flash-medium", "agy", "s-agy", 50)
	ctx = c.ContextFor("claude")
	if strings.Contains(ctx, "Plan: 1, 2, 3") || !strings.Contains(ctx, "Resumen corto") {
		t.Fatalf("claude solo debería recibir los 2 turnos nuevos:\n%s", ctx)
	}
	if c.SessionFor("claude") != "s-claude" || c.LastTarget() != "agy:gemini-3.8-flash-medium" {
		t.Fatal("sesiones o última IA mal guardadas")
	}
}

func TestContextBudget(t *testing.T) {
	c := New("")
	long := strings.Repeat("palabra ", 2000) // 16k caracteres
	for i := 0; i < 10; i++ {
		c.AddExchange("pregunta", long, "claude:sonnet", "claude", "s", 1)
	}
	ctx := c.ContextFor("agy")
	if len(ctx) > maxContextChars+1000 {
		t.Fatalf("el contexto se pasa del presupuesto: %d", len(ctx))
	}
	if !strings.Contains(ctx, "omitidos") || !strings.Contains(ctx, "(recortado)") {
		t.Fatal("debería recortar mensajes largos y omitir los antiguos")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	empty := New("/a")
	if err := s.Save(empty); err != nil {
		t.Fatal(err)
	}
	c := New("/a")
	c.AddExchange("Primera pregunta muy importante", "respuesta", "claude:opus", "claude", "s1", 10)
	if err := s.Save(c); err != nil {
		t.Fatal(err)
	}
	other := New("/b")
	other.AddExchange("otra", "r", "agy:x", "agy", "s2", 1)
	s.Save(other)

	list, _ := s.List("/a", 10)
	if len(list) != 1 || list[0].Title != "Primera pregunta muy importante" || list[0].Turns != 2 {
		t.Fatalf("lista inesperada (las vacías no se guardan, filtra por carpeta): %+v", list)
	}
	got, err := s.Load(c.ID)
	if err != nil || got.SessionFor("claude") != "s1" {
		t.Fatalf("no se recuperó bien: %+v %v", got, err)
	}
	if _, err := s.Load("../../etc/passwd"); err == nil {
		t.Fatal("no debe permitir rutas fuera de la carpeta")
	}
	st, _ := os.Stat(filepath.Join(s.dir, c.ID+".json"))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("permisos deberían ser 0600: %v", st.Mode().Perm())
	}
}

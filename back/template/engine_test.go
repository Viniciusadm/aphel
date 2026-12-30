package template

import (
	"testing"

	"github.com/mitsuhiko/minijinja/minijinja-go/v3"
)

func TestUndefinedMacroArgumentsUseTheirDefault(t *testing.T) {
	environment := minijinja.NewEnvironment()
	source := `{% macro m(a, b=50) %}{{ b }}{% endmacro %}{{ m(1, x.nope) }}|{{ m(1, none) }}|{{ m(1) }}|{{ m(1, b=x.nope) }}`
	if err := environment.AddTemplate("page.html", source); err != nil {
		t.Fatal(err)
	}
	page, err := environment.GetTemplate("page.html")
	if err != nil {
		t.Fatal(err)
	}
	html, err := page.Render(map[string]any{"x": map[string]any{}})
	if err != nil || html != "50|None|50|50" {
		t.Fatalf("got %q, %v", html, err)
	}
}

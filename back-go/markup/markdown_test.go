package markup

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
)

func newRenderer(t testing.TB) *Renderer {
	t.Helper()
	renderer, err := NewRenderer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { renderer.Close(context.Background()) })
	return renderer
}

func TestMatchesTheRustSite(t *testing.T) {
	raw, err := os.ReadFile("testdata/rust.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct{ Markdown, HTML string }
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) == 0 {
		t.Fatal("no vectors")
	}
	renderer := newRenderer(t)
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() {
			for _, vector := range vectors {
				html, err := renderer.Markdown(t.Context(), vector.Markdown, "")
				if err != nil || html != vector.HTML {
					t.Errorf("%q: got %q, %v; want %q", vector.Markdown, html, err, vector.HTML)
				}
			}
		})
	}
	group.Wait()
}

func TestHeadingsAreNumberedInTheirNamespace(t *testing.T) {
	html, err := newRenderer(t).Markdown(t.Context(), "# A\n\n## B {#own}", "ção")
	if err != nil || html != "<h1 id=\"ção-heading-1\">A</h1>\n<h2 id=\"ção-heading-2\">B</h2>\n" {
		t.Fatalf("got %q, %v", html, err)
	}
}

func TestInvalidTextDoesNotBreakTheRenderer(t *testing.T) {
	renderer := newRenderer(t)
	for _, text := range []string{"\xff\xfe", strings.Repeat("[", 20000), strings.Repeat("a ", 1<<20)} {
		if _, err := renderer.Markdown(t.Context(), text, "\xff"); err != nil {
			t.Fatal(err)
		}
	}
	if html, err := renderer.Markdown(t.Context(), "ok", ""); err != nil || html != "<p>ok</p>\n" {
		t.Fatalf("got %q, %v", html, err)
	}
}

func BenchmarkMarkdown(b *testing.B) {
	renderer := newRenderer(b)
	text := strings.Repeat("## Título\n\nTexto com **negrito** e [link](https://exemplo.com).\n\n", 10)
	for b.Loop() {
		if _, err := renderer.Markdown(b.Context(), text, "x"); err != nil {
			b.Fatal(err)
		}
	}
}

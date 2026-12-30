package tagging

import (
	"slices"
	"testing"
)

func TestSlugs(t *testing.T) {
	for name, expected := range map[string]string{"Ação & Reação": "acao-reacao", "  ": unnamedSlug, "---": unnamedSlug, "Nº 1": "n-1"} {
		if got := slugOf(name); got != expected {
			t.Errorf("%q: %q", name, got)
		}
	}
	if _, problem := tidySlug("a--b"); problem == "" {
		t.Error("double hyphens were accepted")
	}
	if name, problem := tidyName("  dois   espaços ", longestName); name != "dois espaços" || problem != "" {
		t.Error(name, problem)
	}
}

func TestSelectedTerms(t *testing.T) {
	const id = "0190a5d4-0000-7000-8000-000000000001"
	if got := idsIn([]any{id, " " + id, "x", 3}); !slices.Equal(got, []string{id}) {
		t.Error(got)
	}
	if got := idsIn("x"); got != nil {
		t.Error(got)
	}
}

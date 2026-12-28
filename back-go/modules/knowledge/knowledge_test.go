package knowledge

import (
	"slices"
	"strings"
	"testing"

	"aphel/contracts/aiknowledge"
	"unicode/utf8"
)

func TestChunksCarryTheTitleAndOnlyTheFirstTheSummary(t *testing.T) {
	long := strings.Repeat("palavra ", 400)
	chunks := content{"Boletos", "Como emitir", "Primeiro.\n\nSegundo.\n\n" + long}.chunks()
	if len(chunks) < 3 || !strings.HasPrefix(chunks[0], "Boletos\n\nComo emitir\n\nPrimeiro.\n\nSegundo.") {
		t.Fatal(len(chunks), chunks[0])
	}
	for _, chunk := range chunks[1:] {
		if !strings.HasPrefix(chunk, "Boletos\n\npalavra") || utf8.RuneCountInString(chunk) > chunkSize+20 {
			t.Error(chunk[:40], len(chunk))
		}
	}
	if found := (content{title: "Só título"}).chunks(); len(found) != 0 {
		t.Error("an article without text has nothing to compare", found)
	}
	if found := (content{title: "A", summary: "b"}).chunks(); !slices.Equal(found, []string{"A\n\nb"}) {
		t.Error(found)
	}
}

func TestOnlySignificantWordsAreSearched(t *testing.T) {
	if found := significant("Como EMITIR a segunda-via, segunda!"); !slices.Equal(found, []string{"como", "emitir", "segunda", "segunda"}) && !slices.Equal(found, []string{"como", "emitir", "segunda"}) {
		t.Error(found)
	}
}

func TestSearchLimits(t *testing.T) {
	eleven := uint32(11)
	for _, input := range []aiknowledge.SearchInput{{Query: " a "}, {Query: strings.Repeat("a", 501)}, {Query: "abc", Limit: &eleven}} {
		if _, _, err := checked(input); err == nil {
			t.Error(input)
		}
	}
}

func TestEntityPublishesItsTexts(t *testing.T) {
	built := entity()
	for _, key := range []string{"title", "summary", "body"} {
		if known := built.Field(key); known == nil || len(known.Writers) == 0 || !built.Field(draft+key).Writable() {
			t.Error(key)
		}
	}
	if built.Field(draft + "title").Labels["pt-BR"] != "Título" {
		t.Error("labels")
	}
}

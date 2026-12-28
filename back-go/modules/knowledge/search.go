package knowledge

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/access"
	"aphel/contracts/ai"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/search"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/text"
)

const (
	codeQuery       = "knowledge_invalid_query"
	shortestQuery   = 2
	longestQuery    = 500
	usualResults    = 5
	mostResults     = 10
	longestExcerpt  = 1500
	byMeaning       = "meaning"
	byText          = "text"
	shortestWord    = 4
	mostWords       = 8
	comparedPerItem = 4
)

type searchInput struct {
	_     payload.Strict
	Query string  `json:"query"`
	Limit *uint32 `json:"limit"`
}

type searchItem struct {
	ArticleID string  `json:"article_id"`
	Title     string  `json:"title"`
	Excerpt   string  `json:"excerpt"`
	Score     float64 `json:"score"`
}

type searchOutput struct {
	Mode  string       `json:"mode"`
	Items []searchItem `json:"items"`
}

var (
	searchKnowledge = module.Operation[searchInput, *searchOutput]{Key: "knowledge.search"}

	inputSchema = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type": "string", "minLength": shortestQuery, "maxLength": longestQuery, "description": "What to look for, in the words of the question",
			},
			"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": mostResults},
		},
		"required":             []string{"query"},
		"additionalProperties": false,
	}
	outputSchema = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"mode": map[string]any{"type": "string", "enum": []string{byMeaning, byText}},
			"items": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
				"article_id": map[string]any{"type": "string"},
				"title":      map[string]any{"type": "string"},
				"excerpt":    map[string]any{"type": "string"},
				"score":      map[string]any{"type": "number"},
			}}},
		},
	}
)

func refused(field, problem string) error {
	refusal := fault.Field("invalid knowledge base search", field, problem)
	refusal.Code = codeQuery
	return refusal
}

func (i searchInput) checked() (words string, limit int, err error) {
	words, limit = strings.TrimSpace(i.Query), usualResults
	if length := utf8.RuneCountInString(words); length < shortestQuery || length > longestQuery {
		return "", 0, refused("query", "write between 2 and 500 characters")
	}
	if i.Limit != nil {
		limit = int(*i.Limit)
	}
	if limit < 1 || limit > mostResults {
		return "", 0, refused("limit", "must be between 1 and 10")
	}
	return words, limit, nil
}

func compareMeaning(ctx context.Context, words string, limit int) ([]searchItem, error) {
	vectors, err := ai.FindVectors(ctx)
	if err != nil {
		return nil, err
	}
	matches, err := vectors.Nearest(ctx, ai.VectorQuery{Task: embedTask, Collection: collection, Text: words, Limit: limit * comparedPerItem})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	matches = slices.DeleteFunc(matches, func(match ai.VectorMatch) bool {
		repeated := seen[match.Group]
		seen[match.Group] = true
		return repeated
	})
	ids := make([]string, len(matches))
	for index, match := range matches {
		ids[index] = match.Group
	}
	texts, err := readable(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := []searchItem{}
	for _, match := range matches {
		found, ok := texts[match.Group]
		if !ok || len(items) == limit {
			continue
		}
		excerpt, chunks := found.summary, found.chunks()
		if position, err := strconv.Atoi(match.ID); err == nil && position >= 0 && position < len(chunks) {
			excerpt = chunks[position]
		}
		items = append(items, searchItem{match.Group, found.title, text.Truncate(excerpt, longestExcerpt), float64(match.Score)})
	}
	return items, nil
}

func look(ctx context.Context, finder search.Finder, words string, limit int) ([]search.Match, error) {
	found, err := finder.Find(ctx, article, words, limit)
	if err != nil && fault.From(err).Kind == fault.Validation {
		return nil, nil
	}
	return found, err
}

func significant(sentence string) []string {
	var words []string
	for _, word := range strings.FieldsFunc(sentence, func(letter rune) bool { return !unicode.IsLetter(letter) && !unicode.IsNumber(letter) }) {
		if utf8.RuneCountInString(word) >= shortestWord {
			words = append(words, strings.ToLower(word))
		}
	}
	return slices.Compact(words)
}

type tally struct {
	search.Match
	words int
}

func eachWord(ctx context.Context, finder search.Finder, sentence string, limit int) ([]search.Match, error) {
	words := significant(sentence)
	if len(words) < 2 {
		return nil, nil
	}
	var tallies []*tally
	for _, word := range words[:min(len(words), mostWords)] {
		hits, err := look(ctx, finder, word, limit)
		if err != nil {
			return nil, err
		}
		for _, hit := range hits {
			position := slices.IndexFunc(tallies, func(known *tally) bool { return known.ID == hit.ID })
			if position < 0 {
				tallies = append(tallies, &tally{hit, 1})
				continue
			}
			tallies[position].Score += hit.Score
			tallies[position].words++
		}
	}
	slices.SortStableFunc(tallies, func(left, right *tally) int {
		return cmp.Or(cmp.Compare(right.words, left.words), cmp.Compare(right.Score, left.Score))
	})
	best := make([]search.Match, min(len(tallies), limit))
	for index := range best {
		best[index] = tallies[index].Match
	}
	return best, nil
}

func compareWords(ctx context.Context, words string, limit int) ([]searchItem, error) {
	items := []searchItem{}
	finder, enabled, err := module.Provider[search.Finder](ctx)
	if err != nil || !enabled {
		return items, err
	}
	found, err := look(ctx, finder, words, limit*2)
	if err == nil && len(found) == 0 {
		found, err = eachWord(ctx, finder, words, limit*2)
	}
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(found))
	for index, hit := range found {
		ids[index] = hit.ID
	}
	texts, err := readable(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, hit := range found {
		if known, ok := texts[hit.ID]; ok && len(items) < limit {
			items = append(items, searchItem{hit.ID, known.title, text.Truncate(known.whole(), longestExcerpt), hit.Score})
		}
	}
	return items, nil
}

func find(ctx context.Context, input searchInput) (*searchOutput, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := scope.Visible(canRead); err != nil {
		return nil, err
	}
	words, limit, err := input.checked()
	if err != nil {
		return nil, err
	}
	ready, err := canCompare(ctx)
	if err != nil {
		return nil, err
	}
	if ready {
		items, err := compareMeaning(ctx, words, limit)
		if err != nil {
			slog.WarnContext(ctx, "knowledge search by meaning failed, using text search", "error", err)
		}
		if len(items) > 0 {
			return &searchOutput{byMeaning, items}, nil
		}
	}
	items, err := compareWords(ctx, words, limit)
	return &searchOutput{byText, items}, err
}

func findForTool(ctx context.Context, input searchInput) (*searchOutput, error) {
	output, err := find(ctx, input)
	if err != nil {
		return nil, err
	}
	uses := make([]aiknowledge.Use, len(output.Items))
	for index, item := range output.Items {
		uses[index] = aiknowledge.Use{Kind: aiknowledge.Procedure, ID: item.ArticleID, Title: item.Title}
	}
	aiknowledge.NoteUse(ctx, "", uses)
	return output, nil
}

package search

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/search"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const (
	usualLimit     = 5
	mostHits       = 20
	mostCandidates = 100
	invalidSearch  = "invalid search"
)

type Result struct {
	Query  string  `json:"query"`
	Groups []Group `json:"groups"`
}

type Group struct {
	RecordType string `json:"record_type"`
	Total      int    `json:"total"`
	Items      []Hit  `json:"items"`
}

type Hit struct {
	ID         string  `json:"id"`
	RecordType string  `json:"record_type"`
	Title      string  `json:"title"`
	Subtitle   *string `json:"subtitle"`
	Score      float64 `json:"score"`
}

type candidate struct {
	id    string
	score float64
}

type finding struct {
	entity  *record.Entity
	scope   *access.Scope
	visible access.Visibility
	set     *fields.Set
	keys    []string
	words   []string
}

func find(ctx context.Context, wanted searchQuery) (*Result, error) {
	written := strings.TrimSpace(wanted.Q)
	words, err := wordsOf(written)
	if err != nil {
		return nil, err
	}
	limit := usualLimit
	if wanted.Limit != nil {
		limit = int(*wanted.Limit)
	}
	if limit < 1 || limit > mostHits {
		return nil, fault.Field(invalidSearch, "limit", "must be between 1 and 20")
	}
	entities, chosen, err := searched(ctx, wanted.Types)
	if err != nil {
		return nil, err
	}
	result := &Result{Query: written, Groups: []Group{}}
	if len(words) == 0 {
		return result, nil
	}
	for _, entity := range entities {
		group, err := findIn(ctx, entity, words, limit)
		if err != nil {
			return nil, err
		}
		if group != nil {
			result.Groups = append(result.Groups, *group)
		}
	}
	if !chosen {
		slices.SortStableFunc(result.Groups, func(a, b Group) int { return cmp.Compare(b.Items[0].Score, a.Items[0].Score) })
	}
	return result, nil
}

func searched(ctx context.Context, types *string) (entities []*record.Entity, chosen bool, err error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, false, err
	}
	if types == nil || strings.TrimSpace(*types) == "" {
		return registry.All(), false, nil
	}
	for item := range strings.SplitSeq(*types, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		entity := registry.Find(item)
		if entity == nil {
			return nil, true, fault.Field(invalidSearch, "types", fmt.Sprintf("unknown record type %q", item))
		}
		if !slices.Contains(entities, entity) {
			entities = append(entities, entity)
		}
	}
	return entities, true, nil
}

func findIn(ctx context.Context, entity *record.Entity, words []string, limit int) (*Group, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if !scope.Has(entity.Read) {
		return nil, nil
	}
	f := &finding{entity: entity, scope: scope, words: words}
	if f.visible, err = scope.Visible(entity.Read); err != nil {
		return nil, err
	}
	if f.set, err = fields.Visible(ctx, entity); err != nil {
		return nil, err
	}
	contents, err := readableContents(ctx, scope, entity.Type)
	if err != nil {
		return nil, err
	}
	for _, known := range indexedFields(f.set) {
		if !f.set.Hides(known.key) {
			f.keys = append(f.keys, known.key)
		}
	}
	f.keys = append(f.keys, contents...)
	if len(f.keys) == 0 {
		return nil, nil
	}
	candidates, err := f.candidates(ctx)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}
	allowed, err := f.readable(ctx, candidates)
	if err != nil || len(allowed) == 0 {
		return nil, err
	}
	page := slices.DeleteFunc(candidates, func(found candidate) bool { return !allowed[found.id] })
	hits, err := f.hits(ctx, page[:min(len(page), limit)])
	return &Group{RecordType: entity.Type, Total: len(allowed), Items: hits}, err
}

func (f *finding) readable(ctx context.Context, candidates []candidate) (map[string]bool, error) {
	ids := make([]string, len(candidates))
	for index, found := range candidates {
		ids[index] = found.id
	}
	wanted := query.ByID(ids...)
	wanted.Archived, wanted.Limit = query.WithoutArchived, len(ids)+1
	plan, err := query.Prepare(ctx, f.entity, wanted)
	if err != nil {
		return nil, err
	}
	if err := plan.ConstrainSearch(ctx); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	visible, _, err := plan.Run(ctx, db)
	allowed := make(map[string]bool, len(visible))
	for _, id := range visible {
		allowed[id] = true
	}
	return allowed, err
}

func (f *finding) hits(ctx context.Context, page []candidate) ([]Hit, error) {
	ids := make([]string, len(page))
	for index, found := range page {
		ids[index] = found.id
	}
	shown, err := displays(ctx, f.entity.Type, ids)
	if err != nil {
		return nil, err
	}
	if err := f.withoutHidden(ctx, ids, shown); err != nil {
		return nil, err
	}
	hits := make([]Hit, len(page))
	for index, found := range page {
		known := shown[found.id]
		hits[index] = Hit{found.id, f.entity.Type, cmp.Or(known.Title, found.id), known.Subtitle, found.score}
	}
	return hits, nil
}

func (f *finding) withoutHidden(ctx context.Context, ids []string, shown map[string]display) error {
	code := codeKey(indexedFields(f.set))
	hides := func(key *string) bool { return key != nil && f.set.Hides(*key) }
	var restricted []string
	for _, id := range ids {
		known, found := shown[id]
		if !found || known.TitleField == nil || f.set.Hides(code) || hides(known.TitleField) || hides(known.SubtitleField) {
			restricted = append(restricted, id)
			delete(shown, id)
		}
	}
	if len(restricted) == 0 {
		return nil
	}
	entries, err := storedEntries(ctx, f.entity.Type, restricted, f.keys)
	for id, own := range entries {
		shown[id] = compose(own, code)
	}
	return err
}

type finder struct{}

func (finder) Find(ctx context.Context, kind, words string, limit int) ([]search.Match, error) {
	most := uint32(min(max(limit, 1), mostHits))
	result, err := find(ctx, searchQuery{Q: words, Types: &kind, Limit: &most})
	if err != nil {
		return nil, err
	}
	var matches []search.Match
	for _, group := range result.Groups {
		for _, hit := range group.Items {
			matches = append(matches, search.Match{ID: hit.ID, Title: hit.Title, Score: hit.Score})
		}
	}
	return matches, nil
}

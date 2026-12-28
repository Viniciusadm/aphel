package site

import (
	"context"
	"slices"
	"strings"

	"aphel/contracts/site"
	"aphel/contracts/tagging"
	"aphel/module"
	"aphel/payload"
)

const siteTerms = "site_terms"

var termEntities = []string{"tagging.tag", "tagging.vocabulary"}

type termMatch struct {
	term tagging.Term
	ids  []string
}

type termGroup struct {
	vocabulary, group string
	terms             []tagging.Term
}

func termsOf(ctx context.Context) (tagging.Terms, error) {
	sources, err := module.Extensions[tagging.Terms](ctx)
	if err != nil || len(sources) == 0 {
		return nil, err
	}
	return sources[0], nil
}

func termTags() []string { return []string{entityTag(termEntities[0]), entityTag(termEntities[1])} }

func classifiedBy(ctx context.Context, entity string) (string, error) {
	declared, err := module.Extensions[tagging.Classification](ctx)
	if err != nil {
		return "", err
	}
	contributed, err := module.Contributions(ctx, tagging.Classifiable)
	if err != nil {
		return "", err
	}
	for _, one := range contributed {
		var classification tagging.Classification
		if payload.Convert(one.Data, &classification) == nil {
			declared = append(declared, classification)
		}
	}
	for _, classification := range declared {
		if classification.Entity == entity {
			return filledRaw(classification.Published), nil
		}
	}
	return "", nil
}

func idsIn(value any) []string {
	items, _ := value.([]any)
	ids := []string{}
	for _, item := range items {
		if id, isText := item.(string); isText {
			ids = append(ids, id)
		}
	}
	return ids
}

func annotateTerms(ctx context.Context, exposure *site.Exposure, found []object) ([]string, error) {
	resolver, err := termsOf(ctx)
	if err != nil || resolver == nil {
		return nil, err
	}
	field, err := classifiedBy(ctx, exposure.Entity)
	if err != nil || field == "" || !exposure.Exposes(field) {
		return nil, err
	}
	var ids []string
	for _, record := range found {
		ids = append(ids, idsIn(record[field])...)
	}
	slices.Sort(ids)
	known := map[string]any{}
	if ids = slices.Compact(ids); len(ids) > 0 {
		resolved, err := resolver.Resolve(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, term := range resolved {
			known[term.ID] = shownTerm(term)
		}
	}
	for _, record := range found {
		selected := []any{}
		for _, id := range idsIn(record[field]) {
			if term, present := known[id]; present {
				selected = append(selected, term)
			}
		}
		record[siteTerms] = selected
	}
	return termTags(), nil
}

func shownTerm(term tagging.Term) object {
	var parent any
	if term.ParentID != nil {
		parent = *term.ParentID
	}
	return object{"id": term.ID, "vocabulary": term.Vocabulary, "name": term.Name, "slug": term.Slug, "parent_id": parent}
}

func findTerm(ctx context.Context, wanted *site.Term, slug string) (*termMatch, error) {
	resolver, err := termsOf(ctx)
	if err != nil || resolver == nil {
		return nil, err
	}
	term, err := resolver.Find(ctx, wanted.Vocabulary, slug)
	if err != nil || term == nil {
		return nil, err
	}
	below, err := resolver.Descendants(ctx, term.ID)
	return &termMatch{*term, append([]string{term.ID}, below...)}, err
}

func termSlugs(ctx context.Context, wanted *site.Term) ([]string, error) {
	resolver, err := termsOf(ctx)
	if err != nil || resolver == nil {
		return nil, err
	}
	all, err := resolver.All(ctx, wanted.Vocabulary)
	slugs := make([]string, len(all))
	for index, term := range all {
		slugs[index] = term.Slug
	}
	return slugs, err
}

func (s *siteRuntime) vocabularies(ctx context.Context, entity string) (object, error) {
	resolver, err := termsOf(ctx)
	if err != nil || resolver == nil {
		return nil, err
	}
	found := object{}
	for _, known := range s.everyRoute() {
		term := known.page.Term
		if term == nil || known.page.Source.Entity != entity || found[term.Vocabulary] != nil {
			continue
		}
		all, err := resolver.All(ctx, term.Vocabulary)
		if err != nil {
			return nil, err
		}
		shown := make([]any, len(all))
		for index, one := range all {
			shown[index] = shownTerm(one)
		}
		found[term.Vocabulary] = shown
	}
	return found, nil
}

func (s *siteRuntime) termPath(ctx context.Context, vocabulary, slug string) (string, error) {
	parameters := map[string]string{site.TermParameter: slug}
	shows := func(known *route) bool { return known.page.Term != nil && known.page.Term.Vocabulary == vocabulary }
	if index := slices.IndexFunc(s.routes, shows); index >= 0 {
		path, _ := s.routes[index].pattern.Build(parameters)
		return path, nil
	}
	index := slices.IndexFunc(s.prefixed, shows)
	if index < 0 {
		return "", nil
	}
	known := s.prefixed[index]
	candidates, err := s.candidates(ctx, known)
	if err != nil {
		return "", err
	}
	for _, candidate := range candidates {
		segment, written := candidate[known.page.Prefix.Field].(string)
		if !written {
			continue
		}
		detail, built := known.pattern.Build(parameters)
		if !built {
			return "", nil
		}
		return "/" + segment + strings.TrimRight(detail, "/"), nil
	}
	return "", nil
}

func publicTerm(ctx context.Context, vocabulary, slug string) (*tagging.Term, error) {
	resolver, err := termsOf(ctx)
	if err != nil || resolver == nil {
		return nil, err
	}
	return resolver.Find(ctx, vocabulary, slug)
}

func (s *siteRuntime) linkableTerms(ctx context.Context) ([]termGroup, error) {
	resolver, err := termsOf(ctx)
	if err != nil || resolver == nil {
		return nil, err
	}
	var found []termGroup
	for _, known := range s.everyRoute() {
		term := known.page.Term
		if term == nil || slices.ContainsFunc(found, func(one termGroup) bool { return one.vocabulary == term.Vocabulary }) {
			continue
		}
		name, err := resolver.VocabularyName(ctx, term.Vocabulary)
		if err != nil {
			return nil, err
		}
		if name == nil {
			name = &term.Vocabulary
		}
		all, err := resolver.All(ctx, term.Vocabulary)
		if err != nil {
			return nil, err
		}
		found = append(found, termGroup{term.Vocabulary, s.ownerName(known.owner) + " · " + *name, all})
	}
	return found, nil
}

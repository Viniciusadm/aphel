package tagging

import (
	"context"
	"slices"

	"aphel/clock"
	"aphel/contracts/tagging"
	"aphel/tenant"
)

type publicTerms struct{}

func shown(tag *Tag) (tagging.Term, bool) {
	if tag == nil || tag.Slug == nil {
		return tagging.Term{}, false
	}
	return tagging.Term{ID: tag.ID, Vocabulary: tag.Vocabulary, Name: tag.Name, Slug: *tag.Slug, ParentID: tag.ParentID}, true
}

func (publicTerms) public(ctx context.Context) (map[string]*Vocabulary, error) {
	known, err := listVocabularies(ctx)
	if err != nil {
		return nil, err
	}
	public := map[string]*Vocabulary{}
	for index := range known {
		if known[index].Public {
			public[known[index].Key] = &known[index]
		}
	}
	return public, nil
}

func (p publicTerms) Resolve(ctx context.Context, written []string) ([]tagging.Term, error) {
	var ids []string
	for _, text := range written {
		if id, valid := clock.ParseID(text); valid && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	public, err := p.public(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := tagsByID(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	var terms []tagging.Term
	for _, id := range ids {
		if term, ok := shown(found[id]); ok && public[term.Vocabulary] != nil {
			terms = append(terms, term)
		}
	}
	return terms, nil
}

func (publicTerms) Find(ctx context.Context, vocabulary, slug string) (*tagging.Term, error) {
	known, err := findVocabularyKey(ctx, vocabulary)
	if err != nil || known == nil || !known.Public {
		return nil, err
	}
	tag, err := findSlug(ctx, known.ID, slug)
	if err != nil {
		return nil, err
	}
	if term, ok := shown(tag); ok {
		return &term, nil
	}
	return nil, nil
}

func (publicTerms) Descendants(ctx context.Context, written string) ([]string, error) {
	root, valid := clock.ParseID(written)
	if !valid {
		return nil, nil
	}
	return tagsBelow(ctx, root)
}

func (p publicTerms) All(ctx context.Context, vocabulary string) ([]tagging.Term, error) {
	known, err := findVocabularyKey(ctx, vocabulary)
	if err != nil || known == nil || !known.Public {
		return nil, err
	}
	stored, err := termsOf(ctx, known.ID)
	if err != nil {
		return nil, err
	}
	var terms []tagging.Term
	for index := range stored {
		if term, ok := shown(&stored[index]); ok {
			terms = append(terms, term)
		}
	}
	return terms, nil
}

func (publicTerms) VocabularyName(ctx context.Context, vocabulary string) (*string, error) {
	known, err := findVocabularyKey(ctx, vocabulary)
	if err != nil || known == nil || !known.Public {
		return nil, err
	}
	return &known.Name, nil
}

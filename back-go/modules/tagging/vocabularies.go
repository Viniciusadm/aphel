package tagging

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/payload"
)

type CreateVocabularyRequest struct {
	_            payload.Strict
	Key          string `json:"key"`
	Name         string `json:"name"`
	Hierarchical bool   `json:"hierarchical,default"`
	Public       bool   `json:"public,default"`
}

type UpdateVocabularyRequest struct {
	_            payload.Strict
	Name         *string `json:"name"`
	Hierarchical *bool   `json:"hierarchical"`
	Public       *bool   `json:"public"`
}

func findVocabulary(ctx context.Context, key string) (*Vocabulary, error) {
	if key = strings.TrimSpace(key); key == "" {
		key = generalVocabulary
	}
	vocabulary, err := findVocabularyKey(ctx, key)
	if err == nil && vocabulary == nil {
		err = fault.New(fault.NotFound, CodeVocabularyNotFound, "the vocabulary was not found")
	}
	return vocabulary, err
}

func createVocabulary(ctx context.Context, request CreateVocabularyRequest) (*Vocabulary, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	var problems fault.Problems
	key := strings.TrimSpace(request.Key)
	if len(key) > longestVocabularyKey || !vocabularyKeyShape.MatchString(key) {
		problems.Check("key", "must start with a letter and use lowercase letters, digits and underscores")
	}
	name, problem := tidyName(request.Name, longestVocabulary)
	problems.Check("name", problem)
	if err := problems.Failure("invalid vocabulary"); err != nil {
		return nil, err
	}
	known, err := listVocabularies(ctx)
	if err != nil {
		return nil, err
	}
	for _, vocabulary := range known {
		if vocabulary.Key == key {
			return nil, fault.Newf(fault.Conflict, "tag_vocabulary_key_taken", "a vocabulary with the key %s already exists", key)
		}
	}
	if len(known) >= mostVocabularies {
		return nil, fault.Newf(fault.Validation, "too_many_tag_vocabularies", "an organization can have at most %d vocabularies", mostVocabularies)
	}
	created := &Vocabulary{ID: clock.NewID(), Key: key, Name: name, Hierarchical: request.Hierarchical, Public: request.Public}
	return created, vocabularies.Create(ctx, created)
}

func updateVocabulary(ctx context.Context, key string, request UpdateVocabularyRequest) (*Vocabulary, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := findVocabulary(ctx, key)
	if err != nil {
		return nil, err
	}
	updated := *current
	if request.Name != nil {
		name, problem := tidyName(*request.Name, longestVocabulary)
		if problem != "" {
			return nil, fault.Field("invalid vocabulary", "name", problem)
		}
		updated.Name = name
	}
	if request.Hierarchical != nil {
		updated.Hierarchical = *request.Hierarchical
	}
	if request.Public != nil {
		updated.Public = *request.Public
	}
	if len(vocabularies.Table.Changes(current, &updated)) == 0 {
		return current, nil
	}
	if current.Hierarchical && !updated.Hierarchical {
		if err := checkFlat(ctx, current); err != nil {
			return nil, err
		}
	}
	return &updated, vocabularies.Update(ctx, current, &updated)
}

func checkFlat(ctx context.Context, vocabulary *Vocabulary) error {
	terms, err := termsOf(ctx, vocabulary.ID)
	if err != nil {
		return err
	}
	for _, term := range terms {
		if term.ParentID != nil {
			return fault.New(fault.Conflict, "tag_vocabulary_has_hierarchy", "some terms are below others; move them to the top level first")
		}
	}
	return nil
}

func deleteVocabulary(ctx context.Context, key string) error {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return err
	}
	current, err := findVocabulary(ctx, key)
	if err != nil {
		return err
	}
	if current.Key == generalVocabulary {
		return fault.New(fault.Conflict, "tag_vocabulary_protected", "the general vocabulary cannot be deleted")
	}
	terms, err := termsOf(ctx, current.ID)
	if err != nil {
		return err
	}
	if len(terms) > 0 {
		return fault.New(fault.Conflict, "tag_vocabulary_not_empty", "the vocabulary still has terms; delete them first")
	}
	return vocabularies.Delete(ctx, current)
}

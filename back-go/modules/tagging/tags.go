package tagging

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/crud"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
)

type CreateTagRequest struct {
	_           payload.Strict
	Vocabulary  *string  `json:"vocabulary"`
	Name        string   `json:"name"`
	Slug        *string  `json:"slug"`
	ParentID    *string  `json:"parent_id"`
	Color       *string  `json:"color"`
	RecordTypes []string `json:"record_types,default"`
}

type UpdateTagRequest struct {
	_           payload.Strict
	Name        *string                  `json:"name"`
	Slug        *string                  `json:"slug"`
	ParentID    payload.Optional[string] `json:"parent_id"`
	Color       *string                  `json:"color"`
	RecordTypes *[]string                `json:"record_types"`
}

type Classifiable struct {
	Entity           string
	Field            string
	Published        string
	Vocabularies     []string
	ManagePermission access.Permission
}

type ClassifiableSource interface {
	Classifiables(ctx context.Context) ([]Classifiable, error)
}

type UsageSource interface {
	TagUses(ctx context.Context, tagID string) (map[string]int64, error)
}

func blank(text string) bool { return strings.TrimSpace(text) == "" }

func requireManage(ctx context.Context, vocabulary string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	sources, err := module.Extensions[ClassifiableSource](ctx)
	if err != nil {
		return err
	}
	for _, source := range sources {
		definitions, err := source.Classifiables(ctx)
		if err != nil {
			return err
		}
		for _, definition := range definitions {
			for _, key := range definition.Vocabularies {
				if key == vocabulary && definition.ManagePermission != "" && scope.Has(definition.ManagePermission) {
					return nil
				}
			}
		}
	}
	return scope.Require(access.SettingsManage)
}

func listTags(ctx context.Context, kind, vocabularyKey string) ([]Tag, error) {
	if !blank(kind) {
		checked, err := checkTaggable(ctx, kind)
		if err != nil {
			return nil, err
		}
		kind = checked
	}
	vocabulary, err := findVocabulary(ctx, vocabularyKey)
	if err != nil {
		return nil, err
	}
	terms, err := termsOf(ctx, vocabulary.ID)
	if err != nil || blank(kind) {
		return terms, err
	}
	var accepted []Tag
	for _, tag := range terms {
		if tag.accepts(kind) {
			accepted = append(accepted, tag)
		}
	}
	return accepted, nil
}

func createTag(ctx context.Context, request CreateTagRequest) (*Tag, error) {
	tag, err := draft(ctx, request)
	if err != nil {
		return nil, err
	}
	vocabulary, err := findVocabulary(ctx, pointed(request.Vocabulary))
	if err != nil {
		return nil, err
	}
	if err := requireManage(ctx, vocabulary.Key); err != nil {
		return nil, err
	}
	tag.VocabularyID, tag.Vocabulary = vocabulary.ID, vocabulary.Key
	used, err := findTaken(ctx, tag, pointed(tag.Slug))
	if err != nil {
		return nil, err
	}
	if used.name {
		return nil, nameTaken(tag.Name)
	}
	if err := checkParent(ctx, tag, vocabulary.Hierarchical); err != nil {
		return nil, err
	}
	if tag.Slug != nil && used.slug {
		return nil, slugTaken(*tag.Slug)
	}
	if tag.Slug == nil {
		if tag.Slug, err = freeSlug(ctx, tag); err != nil {
			return nil, err
		}
	}
	total, err := countTags(ctx)
	if err != nil {
		return nil, err
	}
	if total >= mostTags {
		return nil, fault.Newf(fault.Validation, "too_many_tags", "an organization can have at most %d tags", mostTags)
	}
	return tag, tags.Create(ctx, tag)
}

func draft(ctx context.Context, request CreateTagRequest) (*Tag, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	tag := &Tag{ID: clock.NewID(), CreatedBy: &scope.UserID}
	color := defaultColor
	if request.Color != nil {
		color = *request.Color
	}
	var problem string
	tag.Name, problem = tidyName(request.Name, longestName)
	problems.Check("name", problem)
	tag.Color, problem = tidyColor(color)
	problems.Check("color", problem)
	tag.RecordTypes = tidyRecordTypes(ctx, request.RecordTypes, &problems)
	if request.Slug != nil && !blank(*request.Slug) {
		slug, problem := tidySlug(*request.Slug)
		problems.Check("slug", problem)
		tag.Slug = &slug
	}
	tag.ParentID = tidyParent(request.ParentID, &problems)
	return tag, problems.Failure("invalid tag")
}

func freeSlug(ctx context.Context, tag *Tag) (*string, error) {
	base := slugOf(tag.Name)
	used, err := similarSlugs(ctx, tag.VocabularyID, base)
	if err != nil {
		return nil, err
	}
	for attempt := 1; attempt <= mostSlugAttempts; attempt++ {
		candidate := base
		if attempt > 1 {
			candidate += "-" + strconv.Itoa(attempt)
		}
		if !used[candidate] {
			return &candidate, nil
		}
	}
	return nil, slugTaken(base)
}

func updateTag(ctx context.Context, id string, expected *time.Time, request UpdateTagRequest) (*Tag, error) {
	current, err := findTag(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := requireManage(ctx, current.Vocabulary); err != nil {
		return nil, err
	}
	if err := tags.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	updated, err := edited(ctx, current, request)
	if err != nil {
		return nil, err
	}
	if len(tags.Table.Changes(current, updated)) == 0 {
		return current, nil
	}
	if err := checkMoves(ctx, current, updated); err != nil {
		return nil, err
	}
	var steps []crud.Step
	if len(updated.RecordTypes) > 0 {
		steps = append(steps, removeTaggings(updated, updated.RecordTypes))
	}
	return updated, tags.Update(ctx, current, updated, steps...)
}

func edited(ctx context.Context, current *Tag, request UpdateTagRequest) (*Tag, error) {
	updated := *current
	var problems fault.Problems
	var problem string
	if request.Name != nil {
		updated.Name, problem = tidyName(*request.Name, longestName)
		problems.Check("name", problem)
	}
	if request.Color != nil {
		updated.Color, problem = tidyColor(*request.Color)
		problems.Check("color", problem)
	}
	if request.RecordTypes != nil {
		updated.RecordTypes = tidyRecordTypes(ctx, *request.RecordTypes, &problems)
	}
	if request.Slug != nil {
		slug, problem := tidySlug(*request.Slug)
		problems.Check("slug", problem)
		updated.Slug = &slug
	}
	if request.ParentID.Set {
		updated.ParentID = tidyParent(request.ParentID.Value, &problems)
	}
	return &updated, problems.Failure("invalid tag")
}

func checkMoves(ctx context.Context, current, updated *Tag) error {
	if updated.Name != current.Name || !reflect.DeepEqual(updated.Slug, current.Slug) {
		used, err := findTaken(ctx, updated, pointed(updated.Slug))
		if err != nil {
			return err
		}
		if used.name {
			return nameTaken(updated.Name)
		}
		if used.slug {
			return slugTaken(*updated.Slug)
		}
	}
	if reflect.DeepEqual(updated.ParentID, current.ParentID) {
		return nil
	}
	vocabulary, err := findVocabulary(ctx, current.Vocabulary)
	if err != nil {
		return err
	}
	return checkParent(ctx, updated, vocabulary.Hierarchical)
}

func deleteTag(ctx context.Context, id string) error {
	tag, err := findTag(ctx, id)
	if err != nil {
		return err
	}
	if err := requireManage(ctx, tag.Vocabulary); err != nil {
		return err
	}
	children, err := countChildren(ctx, tag.ID)
	if err != nil {
		return err
	}
	if children > 0 {
		return fault.Newf(fault.Conflict, CodeHasChildren, "%s has terms below it; move or delete them first", tag.Name)
	}
	if err := checkUnused(ctx, tag); err != nil {
		return err
	}
	return tags.Delete(ctx, tag, removeTaggings(tag, nil))
}

func checkUnused(ctx context.Context, tag *Tag) error {
	sources, err := module.Extensions[UsageSource](ctx)
	if err != nil {
		return err
	}
	var total int64
	records := map[string]int64{}
	for _, source := range sources {
		uses, err := source.TagUses(ctx, tag.ID)
		if err != nil {
			return err
		}
		for kind, count := range uses {
			records[kind] += count
			total += count
		}
	}
	if total == 0 {
		return nil
	}
	return fault.Newf(fault.Conflict, CodeInUse, "%s is selected in %d records; remove it from them first", tag.Name, total).
		WithDetails(map[string]any{"records": records})
}

func pointed(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

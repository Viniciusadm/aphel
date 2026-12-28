package tagging

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/module"
)

const (
	CodeTagNotFound        = "tag_not_found"
	CodeNameTaken          = "tag_name_taken"
	CodeSlugTaken          = "tag_slug_taken"
	CodeHasChildren        = "tag_has_children"
	CodeInUse              = "tag_in_use"
	CodeNotAllowed         = "tag_not_allowed"
	CodeNotTaggable        = "record_type_not_taggable"
	CodeVocabularyNotFound = "tag_vocabulary_not_found"
	Taggable               = "tagging.taggable"

	defaultColor      = "#64748b"
	generalVocabulary = "general"
	unnamedSlug       = "termo"

	longestName          = 60
	longestSlug          = 80
	longestVocabularyKey = 48
	longestVocabulary    = 80
	deepestTerm          = 8
	mostTags             = 2000
	mostSlugAttempts     = 50
	mostVocabularies     = 50
)

var (
	colorShape         = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	slugShape          = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	vocabularyKeyShape = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	unsafeForSlug      = regexp.MustCompile(`[^a-z0-9]+`)
	plainLetters       = strings.NewReplacer(
		"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
		"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n")
)

type violations []fault.Violation

func (v *violations) check(field, problem string) {
	if problem != "" {
		*v = append(*v, fault.Violation{Field: field, Message: problem})
	}
}

func (v violations) failure(message string) error {
	if len(v) == 0 {
		return nil
	}
	return fault.Fields(message, v...)
}

func tidyName(written string, longest int) (name, problem string) {
	name = strings.Join(strings.Fields(written), " ")
	switch {
	case name == "":
		return name, "must not be empty"
	case utf8.RuneCountInString(name) > longest:
		return name, "must have at most " + strconv.Itoa(longest) + " characters"
	}
	return name, ""
}

func tidyColor(written string) (color, problem string) {
	color = strings.ToLower(strings.TrimSpace(written))
	if !colorShape.MatchString(color) {
		problem = "must be a hex color like #1f6feb"
	}
	return color, problem
}

func tidySlug(written string) (slug, problem string) {
	slug = strings.ToLower(strings.TrimSpace(written))
	if len(slug) > longestSlug || !slugShape.MatchString(slug) {
		problem = "must use lowercase letters, digits and single hyphens"
	}
	return slug, problem
}

func slugOf(name string) string {
	slug := plainLetters.Replace(strings.ToLower(strings.TrimSpace(name)))
	slug = strings.Trim(unsafeForSlug.ReplaceAllString(slug, "-"), "-")
	if slug = strings.TrimRight(slug[:min(len(slug), longestSlug)], "-"); slug == "" {
		return unnamedSlug
	}
	return slug
}

func checkTaggable(ctx context.Context, written string) (string, error) {
	kind := strings.TrimSpace(written)
	app, err := module.From(ctx)
	if err != nil {
		return "", err
	}
	if app.Custom(kind) {
		return kind, nil
	}
	if entity, known := app.Entity(kind); known && entity.Has(Taggable) {
		return kind, nil
	}
	return "", fault.Newf(fault.Validation, CodeNotTaggable, "%s records cannot be tagged", kind)
}

func tidyRecordTypes(ctx context.Context, written []string, problems *violations) []string {
	kinds := []string{}
	seen := map[string]bool{}
	for index, value := range written {
		kind, err := checkTaggable(ctx, value)
		if err != nil {
			problems.check("record_types."+strconv.Itoa(index), "must be contact, company, deal or a custom object (custom.<key>)")
			continue
		}
		if !seen[kind] {
			seen[kind] = true
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

func (t *Tag) accepts(kind string) bool {
	for _, accepted := range t.RecordTypes {
		if accepted == kind {
			return true
		}
	}
	return len(t.RecordTypes) == 0
}

func tagNotFound() error { return fault.New(fault.NotFound, CodeTagNotFound, "tag was not found") }

func nameTaken(name string) error {
	return fault.Newf(fault.Conflict, CodeNameTaken, "a tag named %s already exists", name)
}

func slugTaken(slug string) error {
	return fault.Newf(fault.Conflict, CodeSlugTaken, "the address %s is already used in this vocabulary", slug)
}

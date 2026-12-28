package site

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"aphel/contracts/site"
	"aphel/module"
	"aphel/record"
	"aphel/sitepack"
)

const (
	recordTarget = "record"
	pageTarget   = "page"
	termTarget   = "term"
	mostListed   = 200
)

var identifierShape = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

type target struct{ kind, first, second string }

func parseTarget(written string) *target {
	parts := strings.SplitN(written, ":", 3)
	if len(parts) != 3 || !identifierShape.MatchString(parts[1]) || !identifierShape.MatchString(parts[2]) ||
		!slices.Contains([]string{recordTarget, pageTarget, termTarget}, parts[0]) {
		return nil
	}
	return &target{parts[0], parts[1], parts[2]}
}

func (t *target) key() string { return t.kind + ":" + t.first + ":" + t.second }

func (t *target) tags() []string {
	switch t.kind {
	case recordTarget:
		return []string{entityTag(t.first)}
	case termTarget:
		return termTags()[:1]
	}
	return nil
}

type resolvedTarget struct {
	path  string
	label *string
}

func firstText(record object, fields ...string) string {
	for _, field := range fields {
		if text := strings.TrimSpace(textAt(record, field)); text != "" {
			return text
		}
	}
	return ""
}

func labelOf(record object) *string {
	if label := firstText(record, "title", "name", "label"); label != "" {
		return &label
	}
	return nil
}

func builtWith(pattern sitepack.Path, field string, record object) string {
	path, _ := pattern.Build(map[string]string{field: textAt(record, field)})
	return path
}

func shows(entity string) func(*route) bool {
	return func(known *route) bool {
		return known.page.Source.Kind == site.Record && known.page.Source.Entity == entity
	}
}

func (r *route) fronts(entity string) bool {
	return r.page.Prefix != nil && r.page.Prefix.Entity == entity && strings.TrimRight(r.page.Path, "/") == ""
}

func (s *siteRuntime) recordPath(entity string, record object) string {
	for _, known := range s.routes {
		if shows(entity)(known) {
			if path := builtWith(known.pattern, known.page.Source.MatchField, record); path != "" {
				return path
			}
		}
	}
	for _, known := range s.prefixed {
		if known.fronts(entity) {
			if segment, written := record[known.page.Prefix.Field].(string); written {
				return "/" + segment
			}
			return ""
		}
		if shows(entity)(known) {
			segment, written := record[sitePrefix].(string)
			detail := builtWith(known.pattern, known.page.Source.MatchField, record)
			if !written || detail == "" {
				return ""
			}
			return "/" + segment + strings.TrimRight(detail, "/")
		}
	}
	return ""
}

func (s *siteRuntime) resolve(ctx context.Context, wanted *target, translation string) (*resolvedTarget, error) {
	switch wanted.kind {
	case pageTarget:
		for _, known := range s.routes {
			if known.owner == wanted.first && known.page.Key == wanted.second {
				return resolvedAt(known.pattern.Build(nil))
			}
		}
		return nil, nil
	case termTarget:
		term, err := publicTerm(ctx, wanted.first, wanted.second)
		if err != nil || term == nil {
			return nil, err
		}
		path, err := s.termPath(ctx, wanted.first, wanted.second)
		if err != nil || path == "" {
			return nil, err
		}
		return &resolvedTarget{path, &term.Name}, nil
	}
	exposure := s.entityExposure(wanted.first)
	if exposure == nil {
		return nil, nil
	}
	record, err := publicRecord(ctx, exposure, "id", wanted.second, nil, translation)
	if err != nil || record == nil {
		return nil, err
	}
	if err := s.prefixesFor(ctx, wanted.first, []object{record}); err != nil {
		return nil, err
	}
	if path := s.recordPath(wanted.first, record); path != "" {
		return &resolvedTarget{path, labelOf(record)}, nil
	}
	return nil, nil
}

func resolvedAt(path string, built bool) (*resolvedTarget, error) {
	if !built {
		return nil, nil
	}
	return &resolvedTarget{path: path}, nil
}

func (s *siteRuntime) prefixesFor(ctx context.Context, entity string, found []object) error {
	if !slices.ContainsFunc(s.prefixed, shows(entity)) {
		return nil
	}
	return s.annotatePrefixes(ctx, entity, found)
}

type listedTarget struct {
	Target string `json:"target"`
	Label  string `json:"label"`
	Group  string `json:"group"`
	Path   string `json:"path"`
}

func (s *siteRuntime) linkable(entity string) bool {
	return slices.ContainsFunc(s.routes, shows(entity)) ||
		slices.ContainsFunc(s.prefixed, func(known *route) bool { return known.fronts(entity) || shows(entity)(known) })
}

func customLabels(ctx context.Context, entity string) (*record.CustomLabels, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	known, err := registry.Require(entity)
	if err != nil {
		return nil, nil
	}
	return known.Custom, nil
}

func (s *siteRuntime) targets(ctx context.Context) ([]listedTarget, error) {
	listed := []listedTarget{}
	for _, known := range s.routes {
		if known.page.Source.Kind == site.Record || known.page.NeedsCustomer() || known.page.Path == "/" {
			continue
		}
		if path, built := known.pattern.Build(nil); built {
			listed = append(listed, listedTarget{(&target{pageTarget, known.owner, known.page.Key}).key(), path, s.ownerName(known.owner), path})
		}
	}
	for index := range s.exposures {
		if !s.linkable(s.exposures[index].Entity) {
			continue
		}
		found, err := s.recordTargets(ctx, &s.exposures[index])
		if err != nil {
			return nil, err
		}
		listed = append(listed, found...)
	}
	groups, err := s.linkableTerms(ctx)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		for _, term := range group.terms {
			path, err := s.termPath(ctx, group.vocabulary, term.Slug)
			if err != nil {
				return nil, err
			}
			if path != "" {
				listed = append(listed, listedTarget{(&target{termTarget, group.vocabulary, term.Slug}).key(), term.Name, group.group, path})
			}
		}
	}
	return listed, nil
}

func (s *siteRuntime) recordTargets(ctx context.Context, shown *exposed) ([]listedTarget, error) {
	labels, err := customLabels(ctx, shown.Entity)
	if err != nil {
		return nil, err
	}
	group := s.ownerName(shown.owner)
	if labels != nil {
		group = labels.Plural
	}
	found, err := matching(ctx, shown.Exposure, nil, "", mostListed, "")
	if err != nil {
		return nil, err
	}
	if err := s.prefixesFor(ctx, shown.Entity, found); err != nil {
		return nil, err
	}
	var listed []listedTarget
	for _, record := range found {
		id, path := textAt(record, "id"), s.recordPath(shown.Entity, record)
		if id == "" || path == "" {
			continue
		}
		listed = append(listed, listedTarget{(&target{recordTarget, shown.Entity, id}).key(), cmp.Or(filledRaw(labelOf(record)), path), group, path})
	}
	return listed, nil
}

func (s *siteRuntime) termAddress(entity string, term any, record object) string {
	parameters := map[string]string{site.TermParameter: textAt(term, "slug")}
	matches := func(known *route) bool {
		return known.page.Term != nil && known.page.Term.Vocabulary == textAt(term, "vocabulary") && known.page.Source.Entity == entity
	}
	if index := slices.IndexFunc(s.routes, matches); index >= 0 {
		path, _ := s.routes[index].pattern.Build(parameters)
		return path
	}
	index := slices.IndexFunc(s.prefixed, matches)
	segment, written := record[sitePrefix].(string)
	if index < 0 || !written {
		return ""
	}
	detail, built := s.prefixed[index].pattern.Build(parameters)
	if !built {
		return ""
	}
	return "/" + segment + strings.TrimRight(detail, "/")
}

func (s *siteRuntime) annotateAddresses(entity string, found []object, prefix string) {
	for _, record := range found {
		if path := s.recordPath(entity, record); path != "" {
			record["url"] = prefix + path
		}
		record["record_type"] = entity
		selected, classified := record[siteTerms].([]any)
		if !classified {
			continue
		}
		shown := make([]any, len(selected))
		for index, term := range selected {
			copied := object{}
			for key, value := range term.(object) {
				copied[key] = value
			}
			if path := s.termAddress(entity, term, record); path != "" {
				copied["url"] = prefix + path
			}
			shown[index] = copied
		}
		record[siteTerms] = shown
	}
}

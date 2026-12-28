package publication

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/approvals"
	"aphel/contracts/publication"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

const (
	stateField       = publication.Key + "_state"
	publishedAtField = "published_at"
	revisedAtField   = "revised_at"
	draftPrefix      = "draft_"
	firstFormat      = 1
)

var states = []string{publication.Draft, publication.Published, publication.Withdrawn}

type mapping struct {
	draft     string
	published string
	file      bool
}

type definition struct {
	entity     *record.Entity
	format     int
	permission access.Permission
	fields     []mapping
}

func declared(ctx context.Context) ([]publication.Declaration, error) {
	found, err := module.Extensions[publication.Declaration](ctx)
	if err != nil {
		return nil, err
	}
	contributed, err := module.Contributions(ctx, publication.Point)
	if err != nil {
		return nil, err
	}
	for _, contribution := range contributed {
		var declaration publication.Declaration
		if err := payload.DecodeValues(contribution.Data, &declaration, "publishable contribution"); err != nil {
			slog.WarnContext(ctx, "ignoring an invalid publishable contribution", "name", contribution.Name, "error", err)
			continue
		}
		found = append(found, declaration)
	}
	return found, nil
}

func moments(ctx context.Context) ([]approvals.MomentDefinition, error) {
	declarations, err := declared(ctx)
	kinds := make([]string, len(declarations))
	for index, declaration := range declarations {
		kinds[index] = declaration.Entity
	}
	slices.Sort(kinds)
	return []approvals.MomentDefinition{{
		Moment: publication.ActivateMoment, Label: "Publication", Target: approvals.SubjectTarget, RecordTypes: slices.Compact(kinds),
	}}, err
}

func definitionOf(ctx context.Context, kind string) (*definition, error) {
	declarations, err := declared(ctx)
	if err != nil {
		return nil, err
	}
	declarations = slices.DeleteFunc(slices.Clone(declarations), func(known publication.Declaration) bool { return known.Entity != kind })
	switch len(declarations) {
	case 0:
		return nil, notPublishable(kind)
	case 1:
	default:
		return nil, malformed(kind, "more than one publication definition")
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity := registry.Find(kind)
	if entity == nil {
		return nil, notPublishable(kind)
	}
	return resolve(entity, declarations[0])
}

func malformed(kind, problem string) error {
	return fault.Newf(fault.Conflict, codeDefinition, "the publication definition of %s is invalid: %s", kind, problem)
}

func resolve(entity *record.Entity, declaration publication.Declaration) (*definition, error) {
	resolved := &definition{entity: entity, format: firstFormat, permission: access.Permission(declaration.Permission)}
	if declaration.Format != nil {
		resolved.format = *declaration.Format
	}
	lifecycle := []string{stateField, publishedAtField, revisedAtField}
	for index := range entity.Fields {
		known := &entity.Fields[index]
		if slices.Contains(known.Writers, publication.Key) && !slices.Contains(lifecycle, known.Key) {
			resolved.fields = append(resolved.fields, mapping{
				draft: draftPrefix + known.Key, published: known.Key,
				file: known.Type.HoldsFiles(),
			})
		}
	}
	if problem := resolved.problem(lifecycle); problem != "" {
		return nil, malformed(entity.Type, problem)
	}
	return resolved, nil
}

func (d *definition) problem(lifecycle []string) string {
	if len(d.fields) == 0 {
		return "no fields"
	}
	for _, mapped := range d.fields {
		draft := d.available(mapped.draft)
		if draft == nil {
			return "unknown field " + mapped.draft
		}
		if draft.OwnerManaged || !draft.Writable() {
			return mapped.draft + " must be editable"
		}
		if problem := d.unprotected(mapped.published); problem != "" {
			return problem
		}
		if d.entity.Field(mapped.published).Type != draft.Type {
			return mapped.draft + " and " + mapped.published + " have different types"
		}
	}
	for _, key := range lifecycle {
		if problem := d.unprotected(key); problem != "" {
			return problem
		}
	}
	for _, state := range states {
		if !slices.ContainsFunc(d.entity.Field(stateField).Options, func(option field.Choice) bool { return option.Value == state }) {
			return stateField + " must offer the options " + strings.Join(states, ", ")
		}
	}
	if d.format == 0 {
		return "format starts at 1"
	}
	return ""
}

func (d *definition) available(key string) *record.Field {
	if known := d.entity.Field(key); known != nil && !known.Unavailable && known.Computed == "" {
		return known
	}
	return nil
}

func (d *definition) unprotected(key string) string {
	known := d.available(key)
	switch {
	case known == nil:
		return "unknown field " + key
	case !known.OwnerManaged || !slices.Contains(known.Writers, publication.Key):
		return key + ` must be read_only with writers = ["` + publication.Key + `"]`
	}
	return ""
}

func (d *definition) mayPublish(ctx context.Context) error { return access.Require(ctx, d.permission) }

func (d *definition) mayEdit(ctx context.Context) error {
	if d.entity.Update == "" {
		return fault.New(fault.Forbidden, codePermissionDenied, "the record type cannot be edited")
	}
	return access.Require(ctx, d.entity.Update)
}

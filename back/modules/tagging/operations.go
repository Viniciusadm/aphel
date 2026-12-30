package tagging

import (
	"context"

	"aphel/contracts/tagging"
	"aphel/module"
)

func binding(action, label string) *module.AutomationBinding {
	return &module.AutomationBinding{
		Action: action, Label: label, Trait: tagging.Taggable, CustomRecords: true, Permission: "update",
		Reference: &module.ReferenceCheck{Field: "tag_id", Kind: tagging.TagReference},
		Config: map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"tag_id": map[string]any{"type": "string", "format": "uuid"}},
			"required":             []string{"tag_id"},
			"additionalProperties": false,
		},
	}
}

var operations = []any{
	module.Handle(tagging.Apply, module.Spec{
		Description: "Tag a record the actor can edit: { record_type, record_id, tag_id } -> { changed, tags }",
		Effect:      module.Writes, Idempotent: true, Durable: true, Automation: binding("add_tag", "Adicionar etiqueta"),
	}, func(ctx context.Context, input tagging.TagRecord) (*tagging.Tagging, error) {
		return tagRecord(ctx, input.RecordType, input.RecordID, input.TagID)
	}),
	module.Handle(tagging.Remove, module.Spec{
		Description: "Remove a tag from a record the actor can edit: { record_type, record_id, tag_id } -> { changed, tags }",
		Effect:      module.Writes, Idempotent: true, Durable: true, Automation: binding("remove_tag", "Remover etiqueta"),
	}, func(ctx context.Context, input tagging.TagRecord) (*tagging.Tagging, error) {
		changed, err := untagRecord(ctx, input.RecordType, input.RecordID, input.TagID)
		if err != nil {
			return nil, err
		}
		summaries, err := recordTags(ctx, input.RecordType, input.RecordID)
		return &tagging.Tagging{Changed: changed, Tags: summaries}, err
	}),
	module.Handle(tagging.List, module.Spec{
		Description: "Tags of the organization with their usage, optionally only those allowed on a record type: { record_type? } -> { data }",
		Effect:      module.Reads,
	}, func(ctx context.Context, input tagging.ListTags) (*tagging.TagList, error) {
		found, err := listTags(ctx, pointed(input.RecordType), pointed(input.Vocabulary))
		listed := &tagging.TagList{Data: make([]tagging.TagInfo, len(found))}
		for index := range found {
			listed.Data[index] = *found[index].info()
		}
		return listed, err
	}),
	module.Handle(tagging.Get, module.Spec{Description: "One tag by id: { id } -> tag", Effect: module.Reads},
		func(ctx context.Context, input tagging.GetTag) (*tagging.TagInfo, error) {
			found, err := findTag(ctx, input.ID)
			if err != nil {
				return nil, err
			}
			return found.info(), nil
		}),
}

func (t *Tag) info() *tagging.TagInfo {
	return &tagging.TagInfo{
		ID: t.ID, Vocabulary: t.Vocabulary, Name: t.Name, Slug: t.Slug, ParentID: t.ParentID, Color: t.Color, RecordTypes: t.RecordTypes,
		UsageCount: t.Usage, CreatedBy: t.CreatedBy, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

package bulk_actions

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/crm"
	"aphel/contracts/exports"
	"aphel/contracts/sequences"
	"aphel/contracts/tagging"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

func supported(ctx context.Context, written string) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	kind := strings.TrimSpace(written)
	entity := registry.Find(kind)
	if entity == nil || len(entity.Bulk) == 0 {
		return nil, unsupported(kind, "actions")
	}
	return entity, nil
}

func unsupported(kind, operation string) error {
	return fault.Newf(fault.Validation, codeNotSupported, "%s records do not support bulk %s", kind, operation)
}

func (a *action) permission(entity *record.Entity) (access.Permission, error) {
	needed, operation := entity.Update, "updates"
	switch a.Kind {
	case enroll:
		if !entity.Has(crm.Sequenceable) {
			return "", unsupported(entity.Type, "sequence enrollment")
		}
		return crm.EnrollSequences, nil
	case archive, unarchive:
		if needed, operation = entity.Action("archive"), "archiving"; entity.ArchivedColumn == "" {
			needed = ""
		}
	case erase:
		needed, operation = entity.Action("delete"), "deletion"
	default:
		if needed == "" {
			needed = entity.Action("update")
		}
	}
	if needed == "" {
		return "", unsupported(entity.Type, operation)
	}
	return needed, nil
}

func invalid(field, message string) error { return fault.Field("invalid bulk action", field, message) }

func (a *action) prepare(ctx context.Context, entity *record.Entity) error {
	needed, err := a.permission(entity)
	if err != nil {
		return err
	}
	if err := access.Require(ctx, needed); err != nil {
		return err
	}
	a.Target = strings.TrimSpace(a.Target)
	switch a.Kind {
	case moveStage:
		if !entity.Has(workflow.Staged) {
			return invalid("action", "move_stage is only available for deals")
		}
	case enroll:
		if _, err := module.Require[sequences.Enrollment](ctx, sequences.CodeUnavailable, "sequence enrollment is not enabled"); err != nil {
			return err
		}
		if a.Target == "" {
			return invalid("sequence_id", "is required")
		}
	case assignOwner:
		if a.Target == "" {
			return invalid("owner_id", "is required")
		}
	case setField:
		return a.prepareField(ctx, entity)
	}
	return nil
}

func (a *action) prepareField(ctx context.Context, entity *record.Entity) error {
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return err
	}
	a.Field = strings.TrimSpace(a.Field)
	if set.Hides(a.Field) {
		return fields.Hidden.Check("field")
	}
	known := set.Active(a.Field)
	if known == nil {
		return invalid("field", "is not a known field")
	}
	if err := known.Access.Check("field"); err != nil {
		return err
	}
	if !known.Custom() && !slices.Contains(entity.Bulk, a.Field) {
		return invalid("field", "cannot be changed in bulk")
	}
	a.Custom = known.Custom()
	return nil
}

func emptySelection() error {
	return fault.New(fault.Validation, codeEmpty, "no records were selected")
}

func tooLarge() error {
	return fault.Newf(fault.Validation, codeTooLarge, "bulk actions are limited to %d records; narrow the filter", mostRecords)
}

func (s *selection) prepare(ctx context.Context, entity *record.Entity) (total int, err error) {
	if err := access.Require(ctx, entity.Read); err != nil {
		return 0, err
	}
	if s.Query == nil {
		if len(s.IDs) > mostRecords {
			return 0, tooLarge()
		}
		if len(s.IDs) == 0 {
			return 0, emptySelection()
		}
		return len(s.IDs), nil
	}
	ids, total, err := query.List(ctx, entity, s.Query.page(0, mostInline))
	if err != nil {
		return 0, err
	}
	if total == 0 {
		return 0, emptySelection()
	}
	if total > mostRecords {
		return 0, tooLarge()
	}
	if total <= mostInline {
		*s, total = chosen(ids), len(ids)
	}
	return total, nil
}

func (s *selection) resolve(ctx context.Context, entity *record.Entity) error {
	var found []string
	for {
		ids, total, err := query.List(ctx, entity, s.Query.page(len(found), recordsAtOnce))
		if err != nil {
			return err
		}
		if total > mostRecords {
			return tooLarge()
		}
		found = append(found, ids...)
		if len(ids) == 0 || len(found) >= total {
			break
		}
	}
	*s = chosen(unique(found))
	return nil
}

func valueText(name string, value any) (any, error) {
	switch value := value.(type) {
	case nil:
		return nil, nil
	case string:
		if value = strings.TrimSpace(value); value == "" {
			return nil, nil
		}
		return value, nil
	case map[string]any, []any:
		return nil, fault.Field("invalid value", name, "must be a text, number or null")
	}
	written, err := payload.Encode(value)
	return string(written), err
}

func (a *action) body(entity *record.Entity) (record.Values, error) {
	switch {
	case a.Kind == moveStage:
		return record.Values{"stage_id": a.Target}, nil
	case a.Custom:
		return record.Values{fields.CustomPrefix: record.Values{a.Field: a.Value}}, nil
	}
	name, value := a.Field, a.Value
	if a.Kind == assignOwner {
		name, value = "owner_id", a.Target
	}
	if !slices.Contains(entity.Bulk, name) {
		return nil, fault.Field("invalid value", name, "cannot be changed in bulk")
	}
	written, err := valueText(name, value)
	return record.Values{name: written}, err
}

func (a *action) apply(ctx context.Context, entity *record.Entity, id string) error {
	switch a.Kind {
	case addTag:
		_, err := tagging.Apply.Call(ctx, tagging.TagRecord{RecordType: entity.Type, RecordID: id, TagID: a.Target})
		return err
	case removeTag:
		_, err := tagging.Remove.Call(ctx, tagging.TagRecord{RecordType: entity.Type, RecordID: id, TagID: a.Target})
		return err
	case enroll:
		_, err := sequences.Start(ctx, sequences.Enroll{SequenceID: a.Target, ContactID: id, RecordType: &entity.Type, Source: sequences.Bulk})
		return err
	case archive, unarchive:
		return records.SetArchived(ctx, entity, id, a.Kind == archive)
	case erase:
		return records.Delete(ctx, entity, id)
	}
	body, err := a.body(entity)
	if err != nil {
		return err
	}
	content, err := payload.Encode(body)
	if err != nil {
		return err
	}
	input, err := records.ReadBody(entity, content)
	if err != nil {
		return err
	}
	return records.Update(ctx, entity, id, input)
}

func export(ctx context.Context, sent exportRequest) (*exports.Job, error) {
	wanted, err := sent.Selection.selection()
	if err != nil {
		return nil, err
	}
	entity, err := supported(ctx, sent.RecordType)
	if err != nil {
		return nil, err
	}
	asked := exports.Query{Sort: []query.Sort{}, Archived: query.WithArchived}
	switch {
	case wanted.Query != nil:
		asked.Filter, asked.Search, asked.Archived = wanted.Query.Filter, wanted.Query.Search, wanted.Query.Archived
	case len(wanted.IDs) == 0:
		return nil, emptySelection()
	case len(wanted.IDs) > mostExported:
		return nil, fault.Newf(fault.Validation, codeTooLarge, "exports of selected records accept at most %d ids; use the filter instead", mostExported)
	default:
		ids := make([]any, len(wanted.IDs))
		for index, id := range wanted.IDs {
			ids[index] = id
		}
		asked.Filter = query.Where("id", query.In, ids)
	}
	requester, err := exports.RequesterOf(ctx)
	if err != nil {
		return nil, err
	}
	return requester.Request(ctx, exports.Request{RecordType: entity.Type, Format: sent.Format, Query: asked, Columns: sent.Columns})
}

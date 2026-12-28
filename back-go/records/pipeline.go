package records

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"

	"aphel/change"
	"aphel/database"
	"aphel/fields"
	"aphel/module"
	"aphel/record"
	"aphel/tenant"
)

type phase string

const (
	saving     phase = "record.saving"
	validating phase = "record.validating"
	saved      phase = "record.saved"
	archiving  phase = "record.archiving"
	deleting   phase = "record.deleting"
)

type FileCleaner func(ctx context.Context, tx *database.Tx, files []string) error

func hooksOf(ctx context.Context, kind string) ([]*record.Hooks, error) {
	declared, err := module.Extensions[*record.Hooks](ctx)
	if err != nil {
		return nil, err
	}
	covering := slices.DeleteFunc(declared, func(hooks *record.Hooks) bool { return !hooks.Cover(kind) })
	slices.SortStableFunc(covering, func(left, right *record.Hooks) int { return cmp.Compare(left.Priority, right.Priority) })
	return covering, nil
}

func runDraft(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	hooks, err := hooksOf(ctx, draft.Entity.Type)
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if hook.Saving != nil {
			if err := hook.Saving(ctx, tx, draft); err != nil {
				return err
			}
		}
	}
	return nil
}

func runWrite(ctx context.Context, tx *database.Tx, write *record.Write, pick func(*record.Hooks) record.WriteHook) error {
	hooks, err := hooksOf(ctx, write.Entity.Type)
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if step := pick(hook); step != nil {
			if err := step(ctx, tx, write); err != nil {
				return err
			}
		}
	}
	return nil
}

func runRemove(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref, pick func(*record.Hooks) record.RemoveHook) error {
	hooks, err := hooksOf(ctx, entity.Type)
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if step := pick(hook); step != nil {
			if err := step(ctx, tx, entity, subject); err != nil {
				return err
			}
		}
	}
	return nil
}

func Saving(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	state := begin(tx, draft.Record, string(saving), draft.Before)
	state.Proposed = proposed(draft)
	return runDraft(ctx, tx, draft)
}

func proposed(draft *record.Draft) *record.Snapshot {
	merged := &record.Snapshot{Values: record.Values{}, Custom: record.Values{}}
	if draft.Before != nil {
		maps.Copy(merged.Values, draft.Before.Values)
		maps.Copy(merged.Custom, draft.Before.Custom)
	}
	maps.Copy(merged.Values, draft.Values)
	maps.Copy(merged.Custom, draft.Custom)
	return merged
}

func Validate(ctx context.Context, tx *database.Tx, write *record.Write, custom record.Values) error {
	if state := StateOf(tx, write.Record); state != nil {
		state.Phase, state.Proposed = string(validating), &record.Snapshot{Values: write.Values, Custom: custom}
	}
	if err := checkOwnership(ctx, tx, write); err != nil {
		return err
	}
	values := maps.Clone(custom)
	if values == nil {
		values = record.Values{}
	}
	maps.Copy(values, write.Values)
	if err := checkReferences(ctx, tx, write.Entity, write.Record, values); err != nil {
		return err
	}
	return runWrite(ctx, tx, write, func(hooks *record.Hooks) record.WriteHook { return hooks.Validating })
}

func Saved(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if state := StateOf(tx, write.Record); state != nil {
		state.Phase = string(saved)
	}
	if err := runWrite(ctx, tx, write, func(hooks *record.Hooks) record.WriteHook { return hooks.Saved }); err != nil {
		return err
	}
	hooks, err := hooksOf(ctx, write.Entity.Type)
	if err == nil && slices.ContainsFunc(hooks, func(hook *record.Hooks) bool { return hook.Committed != nil }) {
		tx.AfterCommit(func(ctx context.Context) { committed(ctx, write) })
	}
	return err
}

func committed(ctx context.Context, write *record.Write) {
	db, err := tenant.DB(ctx)
	if err == nil {
		err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			return runWrite(ctx, tx, write, func(hooks *record.Hooks) record.WriteHook { return hooks.Committed })
		})
	}
	if err != nil {
		slog.WarnContext(ctx, "a step after saving a record failed", "record_type", write.Record.Type, "record_id", write.Record.ID, "error", err)
	}
}

func Archiving(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
	before, err := Locked(ctx, tx, entity, subject.ID)
	if err != nil {
		return err
	}
	begin(tx, subject, string(archiving), before)
	return runRemove(ctx, tx, entity, subject, func(hooks *record.Hooks) record.RemoveHook { return hooks.Archiving })
}

func Deleting(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref, before *record.Snapshot) error {
	begin(tx, subject, string(deleting), before)
	if err := applyDeletePolicies(ctx, tx, entity, subject); err != nil {
		return err
	}
	return runRemove(ctx, tx, entity, subject, func(hooks *record.Hooks) record.RemoveHook { return hooks.Deleting })
}

func Deleted(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
	if err := runRemove(ctx, tx, entity, subject, func(hooks *record.Hooks) record.RemoveHook { return hooks.Deleted }); err != nil {
		return err
	}
	return fields.ReleaseUnique(ctx, tx, subject)
}

func Restored(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
	current, err := Locked(ctx, tx, entity, subject.ID)
	if err != nil {
		return err
	}
	if current != nil {
		values := maps.Clone(current.Custom)
		maps.Copy(values, current.Values)
		if err := checkReferences(ctx, tx, entity, subject, values); err != nil {
			return err
		}
	}
	if err := fields.ReserveUnique(ctx, tx, entity, subject); err != nil {
		return err
	}
	return runRemove(ctx, tx, entity, subject, func(hooks *record.Hooks) record.RemoveHook { return hooks.Restored })
}

func Purged(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
	if err := applyDeletePolicies(ctx, tx, entity, subject); err != nil {
		return err
	}
	cleared := map[string]bool{}
	for _, known := range selected(entity, func(known *record.Field) bool { return known.Extension != nil }) {
		side := known.Extension
		if cleared[side.Table] {
			continue
		}
		cleared[side.Table] = true
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+database.Quote(side.Table)+" WHERE "+database.Quote(side.RecordColumn)+" = ?", subject.ID); err != nil {
			return err
		}
	}
	if err := runRemove(ctx, tx, entity, subject, func(hooks *record.Hooks) record.RemoveHook { return hooks.Purged }); err != nil {
		return err
	}
	if err := fields.Erase(ctx, tx, subject); err != nil {
		return err
	}
	return purgeTraces(ctx, tx, subject)
}

func purgeTraces(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM record_relations WHERE (from_id = ? OR to_id = ?)", subject.ID, subject.ID); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "DELETE v FROM custom_field_values v JOIN field_definitions f ON f.id = v.field_id WHERE f.field_type = 'record' "+
		"AND JSON_UNQUOTE(JSON_EXTRACT(f.config, '$.target_record_type')) = ? AND v.value_text = ?", subject.Type, subject.ID); err != nil {
		return err
	}
	attached, err := database.All(ctx, tx, database.Value[string], "SELECT file_id FROM attachments WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	if err != nil {
		return err
	}
	for _, table := range []string{"attachments", "record_shares"} {
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+table+" WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID); err != nil {
			return err
		}
	}
	cleaners, err := module.Extensions[FileCleaner](ctx)
	if err != nil || len(attached) == 0 {
		return err
	}
	for _, clean := range cleaners {
		if err := clean(ctx, tx, attached); err != nil {
			return err
		}
	}
	return nil
}

func Show(ctx context.Context, entity *record.Entity, items []record.Values) error {
	hooks, err := hooksOf(ctx, entity.Type)
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if hook.Showing != nil {
			if err := hook.Showing(ctx, entity, items); err != nil {
				return err
			}
		}
	}
	redaction, err := fields.RedactionFor(ctx, entity)
	if err != nil {
		return err
	}
	for _, item := range items {
		redaction.Apply(item)
	}
	return nil
}

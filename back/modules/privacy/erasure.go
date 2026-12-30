package privacy

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/privacy"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/files"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/redaction"
)

var errUntouched = errors.New("the record was not touched")

type erased struct {
	attachments int
	history     int
	files       int
}

func protected(entity *record.Entity, key string) bool {
	guarded, err := contract.ProtectedFields(entity)
	if err != nil || slices.Contains(guarded, key) {
		return true
	}
	system := entity.Field(key)
	return system != nil && (!system.Writable() || entity.OwnerColumn != "" && entity.OwnerColumn == system.StoredIn())
}

func assignments(entity *record.Entity, known []*fields.Resolved) (keys []string, values []records.Assignment) {
	assign := func(key string, value records.Assignment) {
		if !slices.ContainsFunc(values, func(other records.Assignment) bool { return other.Column == value.Column }) {
			keys, values = append(keys, key), append(values, value)
		}
	}
	for _, one := range known {
		if one.Custom() || protected(entity, one.Key) || required(one) && !one.Type.Textual() {
			continue
		}
		value := records.Assignment{Column: columnOf(one)}
		if required(one) {
			mark := redaction.Mark
			value.Value = &mark
		}
		assign(one.Key, value)
	}
	for _, column := range entity.FreeText {
		assign(column, records.Assignment{Column: column})
	}
	return keys, values
}

func addMentions(wanted *redaction.Redaction, known *fields.Resolved, value any) {
	if sensitive(known) || known.Type.Among(field.Email, field.Phone) {
		wanted.AddMentions(value)
		return
	}
	wanted.AddIdentifiers(value)
}

func redactionOf(entity *record.Entity, inspected *records.Inspected, known []*fields.Resolved) *redaction.Redaction {
	wanted := redaction.New()
	for _, one := range known {
		values := inspected.Custom
		if !one.Custom() {
			if protected(entity, one.Key) {
				continue
			}
			values = inspected.Values
		} else {
			wanted.AddField(fields.CustomPath(one.Key))
		}
		wanted.AddField(one.Key)
		if value, given := values[one.Key]; given {
			wanted.AddValues(value)
			addMentions(wanted, one, value)
		}
	}
	if slices.ContainsFunc(known, func(one *fields.Resolved) bool { return one.Key == entity.Title }) {
		if name, textual := inspected.Values[entity.Title].(string); textual {
			wanted.AddFullName(name)
		}
	}
	for _, column := range entity.FreeText {
		wanted.AddField(column)
		if value, given := inspected.Values[column]; given {
			wanted.AddValues(value)
		}
	}
	return wanted
}

func look(ctx context.Context, subject change.Ref) (*record.Entity, *records.Inspected, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	entity, err := registry.Require(subject.Type)
	if err != nil {
		return nil, nil, err
	}
	inspected, err := records.Inspect(ctx, entity, subject.ID)
	return entity, inspected, err
}

func inspect(ctx context.Context, subject change.Ref) (entity *record.Entity, inspected *records.Inspected, known []*fields.Resolved, err error) {
	if entity, inspected, err = look(ctx, subject); err != nil || inspected == nil {
		return entity, nil, nil, err
	}
	known, err = personalFields(ctx, entity)
	return entity, inspected, known, err
}

func (s *stored) wholeRedaction(ctx context.Context, sources []*contract.Source) (*redaction.Redaction, error) {
	whole := redaction.New()
	for _, subject := range s.Targets.records {
		entity, inspected, known, err := inspect(ctx, subject)
		if err != nil {
			return nil, err
		}
		if _, err := contract.ProtectedFields(entity); err != nil {
			return nil, err
		}
		if inspected != nil {
			whole.Merge(redactionOf(entity, inspected, known))
		}
	}
	for _, source := range sources {
		snapshot, err := snapshotOf(ctx, source, &s.Targets)
		if err != nil {
			return nil, err
		}
		for _, identifier := range snapshot.Identifiers {
			whole.AddValues(identifier)
			whole.AddIdentifiers(identifier)
		}
	}
	return whole, nil
}

func (s *stored) erase(ctx context.Context) (*outcome, error) {
	sum := newReport()
	if _, err := s.runExternal(ctx, sum); err != nil {
		return nil, err
	}
	sources, err := available(ctx)
	if err != nil {
		return nil, err
	}
	whole, err := s.wholeRedaction(ctx, sources)
	if err != nil {
		return nil, err
	}
	if err := s.eraseSources(ctx, sources, whole, sum); err != nil {
		return nil, err
	}
	for _, subject := range s.Targets.records {
		done, err := s.eraseRecord(ctx, subject)
		switch {
		case err != nil:
			slog.WarnContext(ctx, "a record of a privacy request could not be processed", "record_type", subject.Type, "record_id", subject.ID, "error", err)
			sum.Errors++
		case done == nil:
			sum.Skipped++
		default:
			sum.Records++
			sum.Attachments += done.attachments
			sum.HistoryEntries += done.history
			sum.Files += done.files
		}
	}
	return &outcome{report: sum}, nil
}

func (s *stored) eraseRecord(ctx context.Context, subject change.Ref) (*erased, error) {
	entity, inspected, known, err := inspect(ctx, subject)
	if err != nil || inspected == nil {
		return nil, err
	}
	wanted, done := redactionOf(entity, inspected, known), &erased{}
	var orphans []*files.File
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		claimed, err := s.claim(ctx, tx, subject)
		if err != nil || !claimed {
			return errors.Join(err, unless(claimed))
		}
		if done.history, err = redactHistory(ctx, tx, subject, wanted); err != nil {
			return err
		}
		changes, event := []change.Field{change.Redacted("record")}, entity.Type+".purged"
		if s.Kind == contract.Anonymize {
			event = entity.Type + ".anonymized"
			changes, orphans, err = anonymize(ctx, tx, entity, subject, known, done)
		} else {
			err = purge(ctx, tx, entity, subject, done)
		}
		if err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Record: &subject, Type: event, Payload: map[string]any{"privacy_request_id": s.ID}, Changes: changes})
	})
	switch {
	case errors.Is(err, errUnclaimed):
		return &erased{}, nil
	case errors.Is(err, errUntouched):
		return nil, nil
	case err != nil:
		return nil, err
	}
	removed, err := removeFiles(ctx, orphans)
	done.files += removed
	return done, err
}

var errUnclaimed = errors.New("the record was already processed")

func unless(claimed bool) error {
	if claimed {
		return nil
	}
	return errUnclaimed
}

func anonymize(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref, known []*fields.Resolved, done *erased) (changes []change.Field, orphans []*files.File, err error) {
	if done.attachments, orphans, err = detachAll(ctx, tx, subject); err != nil {
		return nil, nil, err
	}
	keys, values := assignments(entity, known)
	if _, err := records.WriteTexts(ctx, tx, entity, subject.ID, values); err != nil {
		return nil, nil, err
	}
	for _, key := range keys {
		changes = append(changes, change.Redacted(key))
	}
	var custom []string
	for _, one := range known {
		if one.Custom() {
			custom = append(custom, one.ID)
			changes = append(changes, change.Redacted(fields.CustomPath(one.Key)))
		}
	}
	if len(custom) > 0 {
		err = fields.EraseValues(ctx, tx, subject, custom)
	}
	return changes, orphans, err
}

func purge(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref, done *erased) error {
	attached, err := attachedFiles(ctx, tx, subject)
	if err != nil {
		return err
	}
	if err := records.Purged(ctx, tx, entity, subject); err != nil {
		return err
	}
	if _, err := records.MarkDeleted(ctx, tx, entity, subject.ID, clock.Now()); err != nil {
		return err
	}
	removed, err := records.Purge(ctx, tx, entity, subject.ID)
	if err != nil {
		return err
	}
	if !removed {
		return errUntouched
	}
	done.attachments = len(attached)
	done.files, err = goneFiles(ctx, tx, attached)
	return err
}

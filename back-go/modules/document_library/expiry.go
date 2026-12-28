package document_library

import (
	"context"
	"log/slog"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/jobs"
	"aphel/module"
	"aphel/modules/document_library/reading"
	"aphel/records"
	"aphel/tenant"
)

const expireJob = "document_library.expire"

func watch(ctx context.Context, _ jobs.Reserved) error {
	ctx = access.With(ctx, access.System())
	now, err := today(ctx)
	if err != nil {
		return err
	}
	kinds, err := everyKind(ctx)
	if err != nil {
		return err
	}
	ended, err := expireDue(ctx, kinds, now)
	if err != nil {
		return err
	}
	warned, err := warnDue(ctx, kinds, now)
	if err != nil {
		return err
	}
	noticed, err := noticeMissing(ctx, kinds)
	if ended+warned+noticed > 0 {
		slog.InfoContext(ctx, "documents checked", "expired", ended, "expiring", warned, "missing", noticed)
	}
	return err
}

func kindByID(kinds []reading.Kind, id string) *reading.Kind {
	for index := range kinds {
		if kinds[index].ID == id {
			return &kinds[index]
		}
	}
	return nil
}

func (d *document) notice(ctx context.Context, kind *reading.Kind, event string, mark func(context.Context, *database.Tx, string) (bool, error), changes ...change.Field) (marked bool, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	var name *string
	if kind != nil {
		name = &kind.Name
	}
	return marked, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		if marked, err = mark(ctx, tx, d.ID); err != nil || !marked {
			return err
		}
		return d.announce(ctx, tx, event, map[string]any{"document_type_name": name, "expires_on": d.ExpiresOn}, changes...)
	})
}

func expireDue(ctx context.Context, kinds []reading.Kind, now clock.Day) (ended int, err error) {
	due, err := dueToExpire(ctx, now)
	if err != nil {
		return 0, err
	}
	for index := range due {
		marked, err := due[index].notice(ctx, kindByID(kinds, due[index].KindID), eventExpired, markExpired, change.Field{Field: "status", Old: statusValid, New: statusExpired})
		if err != nil {
			return ended, err
		}
		if marked {
			ended++
		}
	}
	return ended, nil
}

func warnDue(ctx context.Context, kinds []reading.Kind, now clock.Day) (warned int, err error) {
	due, err := dueToWarn(ctx, now)
	if err != nil {
		return 0, err
	}
	for index := range due {
		kept := &due[index]
		kind := kindByID(kinds, kept.KindID)
		if kind != nil && kind.Tracking != nil {
			entity, enabled, err := module.EnabledEntity(ctx, kept.RecordType)
			if err != nil {
				return warned, err
			}
			if !enabled {
				continue
			}
			values, err := records.Load(ctx, entity, kept.RecordID)
			if err != nil {
				return warned, err
			}
			if !tracked(kind, values) {
				continue
			}
		}
		marked, err := kept.notice(ctx, kind, eventExpiring, markWarned)
		if err != nil {
			return warned, err
		}
		if marked {
			warned++
		}
	}
	return warned, nil
}

func noticeMissing(ctx context.Context, kinds []reading.Kind) (noticed int, err error) {
	var recordTypes []string
	for index := range kinds {
		if kinds[index].Active && kinds[index].Expected {
			recordTypes = append(recordTypes, kinds[index].RecordTypes...)
		}
	}
	slices.Sort(recordTypes)
	for _, recordType := range slices.Compact(recordTypes) {
		expected := slices.DeleteFunc(slices.Clone(kinds), func(kind reading.Kind) bool {
			return !kind.Active || !kind.Expected || !kind.Keeps(recordType)
		})
		known, err := gapsOf(ctx, recordType)
		if err != nil {
			return noticed, err
		}
		err = eachPage(ctx, recordType, "", func(page []listed) error {
			added, err := compareGaps(ctx, recordType, expected, known, page)
			noticed += added
			return err
		})
		if err != nil {
			return noticed, err
		}
	}
	return noticed, nil
}

func compareGaps(ctx context.Context, recordType string, expected []reading.Kind, known map[gap]bool, page []listed) (noticed int, err error) {
	kept, err := bestFor(ctx, recordType, page)
	if err != nil {
		return 0, err
	}
	for _, subject := range page {
		for index := range expected {
			kind := &expected[index]
			place := gap{subject.id, kind.ID}
			absent := kept[place] == nil && tracked(kind, subject.values)
			switch {
			case absent && !known[place]:
				added, err := noticeGap(ctx, recordType, kind, place)
				if err != nil {
					return noticed, err
				}
				if added {
					noticed++
				}
			case !absent && known[place]:
				if err := deleteGap(ctx, recordType, place); err != nil {
					return noticed, err
				}
			}
		}
	}
	return noticed, nil
}

func noticeGap(ctx context.Context, recordType string, kind *reading.Kind, place gap) (added bool, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return added, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		if added, err = insertGap(ctx, tx, recordType, place); err != nil || !added {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: recordType, ID: place.record}, Type: eventMissing, Payload: map[string]any{
			"document_type": kind.Key, "document_type_name": kind.Name, "record_type": recordType, "record_id": place.record,
		}})
	})
}

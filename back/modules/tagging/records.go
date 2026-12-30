package tagging

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/tagging"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const mostRecords = 100

type RecordTags struct {
	RecordID string               `json:"record_id"`
	Tags     []tagging.TagSummary `json:"tags"`
}

type target struct {
	entity *record.Entity
	change.Ref
}

func recordDenied() error {
	return fault.New(fault.Forbidden, access.CodePermissionDenied, "the record does not exist or cannot be changed")
}

func taggableEntity(ctx context.Context, written string) (*record.Entity, error) {
	kind, err := checkTaggable(ctx, written)
	if err != nil {
		return nil, err
	}
	entity, enabled, err := module.EnabledEntity(ctx, kind)
	if err == nil && !enabled {
		err = recordDenied()
	}
	return entity, err
}

func findTarget(ctx context.Context, kind, written string) (target, error) {
	entity, err := taggableEntity(ctx, kind)
	if err != nil {
		return target{}, err
	}
	id, ok := clock.ParseID(written)
	if !ok {
		return target{}, recordDenied()
	}
	return target{entity, change.Ref{Type: entity.Type, ID: id}}, nil
}

func (t target) check(ctx context.Context, permission access.Permission) error {
	allowed, err := query.Allows(ctx, t.entity, permission, t.ID)
	if err == nil && !allowed {
		err = recordDenied()
	}
	return err
}

func recordTags(ctx context.Context, kind, id string) ([]tagging.TagSummary, error) {
	found, err := findTarget(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	if err := found.check(ctx, found.entity.Read); err != nil {
		return nil, err
	}
	return tagsOn(ctx, found.Ref)
}

func tagsOn(ctx context.Context, record change.Ref) ([]tagging.TagSummary, error) {
	found, err := summariesOf(ctx, record.Type, []string{record.ID})
	summaries := []tagging.TagSummary{}
	for _, entry := range found {
		summaries = append(summaries, entry.tag)
	}
	return summaries, err
}

func tagsOfRecords(ctx context.Context, kind, list string) ([]RecordTags, error) {
	entity, err := taggableEntity(ctx, kind)
	if err != nil {
		return nil, err
	}
	var ids []string
	for written := range strings.SplitSeq(list, ",") {
		if blank(written) {
			continue
		}
		id, ok := clock.ParseID(written)
		if !ok {
			return nil, fault.Field("invalid ids", "ids", "must be a list of record ids")
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > mostRecords {
		return nil, fault.Field("invalid ids", "ids", "at most "+strconv.Itoa(mostRecords)+" ids are allowed")
	}
	entries := []RecordTags{}
	if len(ids) == 0 {
		return entries, nil
	}
	visible, err := query.Allowed(ctx, entity, entity.Read, ids)
	if err != nil {
		return nil, err
	}
	grouped, err := tagsByRecord(ctx, entity.Type, visible)
	if err != nil {
		return nil, err
	}
	slices.Sort(visible)
	for _, id := range visible {
		if summaries, ok := grouped[id]; ok {
			entries = append(entries, RecordTags{id, summaries})
		}
	}
	return entries, nil
}

func changeable(ctx context.Context, kind, id, tagID string) (target, *Tag, error) {
	found, err := findTarget(ctx, kind, id)
	if err != nil {
		return found, nil, err
	}
	tag, err := findTag(ctx, tagID)
	if err != nil {
		return found, nil, err
	}
	return found, tag, found.check(ctx, found.entity.Update)
}

func tagRecord(ctx context.Context, kind, id, tagID string) (*tagging.Tagging, error) {
	found, tag, err := changeable(ctx, kind, id, tagID)
	if err != nil {
		return nil, err
	}
	if !tag.accepts(found.Type) {
		return nil, fault.Newf(fault.Validation, CodeNotAllowed, "tag %s cannot be used on %s records", tag.Name, found.Type)
	}
	changed, err := retag(ctx, found, tag, eventTagged, change.Field{Field: "tags", New: tag.Name}, addTagging)
	if err != nil {
		return nil, err
	}
	if err := found.check(ctx, found.entity.Read); err != nil {
		return nil, err
	}
	summaries, err := tagsOn(ctx, found.Ref)
	return &tagging.Tagging{Changed: changed, Tags: summaries}, err
}

func untagRecord(ctx context.Context, kind, id, tagID string) (bool, error) {
	found, tag, err := changeable(ctx, kind, id, tagID)
	if err != nil {
		return false, err
	}
	return retag(ctx, found, tag, eventUntagged, change.Field{Field: "tags", Old: tag.Name}, removeTagging)
}

func retag(ctx context.Context, found target, tag *Tag, event string, changed change.Field,
	write func(context.Context, *database.Tx, *Tag, change.Ref) (bool, error)) (done bool, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if done, err = write(ctx, tx, tag, found.Ref); err != nil || !done {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record:  &found.Ref,
			Type:    event,
			Payload: map[string]any{"record_type": found.Type, "tag_id": tag.ID, "tag_name": tag.Name, "tag_color": tag.Color},
			Changes: []change.Field{changed},
		})
	})
	return done, err
}

func tagsByRecord(ctx context.Context, kind string, ids []string) (map[string][]tagging.TagSummary, error) {
	found, err := summariesOf(ctx, kind, ids)
	grouped := map[string][]tagging.TagSummary{}
	for _, entry := range found {
		grouped[entry.recordID] = append(grouped[entry.recordID], entry.tag)
	}
	return grouped, err
}

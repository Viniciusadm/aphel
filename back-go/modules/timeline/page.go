package timeline

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/timeline"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/module"
)

const (
	usualPage   = 25
	largestPage = 100
	longestID   = 200
)

var entryID = regexp.MustCompile(`^[A-Za-z0-9:_.-]+$`)

func authorized(ctx context.Context, wanted timeline.Query) (change.Ref, error) {
	subject, err := files.ParseRecord(wanted.RecordType, wanted.RecordID)
	if err != nil {
		return subject, err
	}
	entity, enabled, err := module.EnabledEntity(ctx, subject.Type)
	if err != nil {
		return subject, err
	}
	if entity != nil && !enabled {
		return subject, module.Disabled()
	}
	readable, err := files.CanRead(ctx, subject)
	if err == nil && !readable {
		err = fault.New(fault.Forbidden, access.CodePermissionDenied, "missing read access to the record")
	}
	return subject, err
}

func requested(ctx context.Context, wanted timeline.Query) (*timeline.Request, error) {
	subject, err := authorized(ctx, wanted)
	if err != nil {
		return nil, err
	}
	known, err := catalog(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(known))
	for index, kind := range known {
		keys[index] = kind.Key
	}
	request := &timeline.Request{Subject: subject, Limit: usualPage + 1}
	var problems fault.Problems
	if wanted.Kinds != nil {
		for key := range strings.SplitSeq(*wanted.Kinds, ",") {
			if key = strings.TrimSpace(key); key != "" {
				request.Kinds = append(request.Kinds, key)
			}
		}
	}
	if len(request.Kinds) == 0 {
		request.Kinds = keys
	}
	if slices.ContainsFunc(request.Kinds, func(key string) bool { return !slices.Contains(keys, key) }) {
		problems.Check("kinds", "must list contributed timeline kinds")
	}
	if wanted.Cursor != nil && strings.TrimSpace(*wanted.Cursor) != "" {
		if request.Cursor = timeline.DecodeCursor(strings.TrimSpace(*wanted.Cursor)); request.Cursor == nil {
			problems.Check("cursor", "is not a valid cursor")
		}
	}
	if wanted.PerPage != nil {
		if *wanted.PerPage < 1 || *wanted.PerPage > largestPage {
			problems.Check("per_page", "must be between 1 and 100")
		}
		request.Limit = int(*wanted.PerPage) + 1
	}
	return request, problems.Failure("invalid timeline query")
}

func page(ctx context.Context, wanted timeline.Query) (*timeline.Page, error) {
	request, err := requested(ctx, wanted)
	if err != nil {
		return nil, err
	}
	entries, err := gather(ctx, request)
	if err != nil {
		return nil, err
	}
	answer := &timeline.Page{}
	if len(entries) >= request.Limit {
		entries = entries[:request.Limit-1]
		last := entries[len(entries)-1]
		cursor := timeline.Cursor{At: last.OccurredAt, Item: last.ID}.Encode()
		answer.Meta.NextCursor = &cursor
	}
	if err := mask(ctx, entries); err != nil {
		return nil, err
	}
	answer.Data = make([]timeline.Item, len(entries))
	for index, entry := range entries {
		answer.Data[index] = timeline.Item{
			ID: entry.ID, Kind: entry.Kind, OccurredAt: clock.Text(entry.OccurredAt), Actor: entry.Actor,
			Title: entry.Title, Body: entry.Body, Record: entry.Record, Metadata: entry.Metadata,
		}
	}
	return answer, nil
}

func gather(ctx context.Context, request *timeline.Request) ([]timeline.Entry, error) {
	sources, err := module.Extensions[*timeline.Source](ctx)
	if err != nil {
		return nil, err
	}
	var entries []timeline.Entry
	known := map[string]bool{}
	for _, source := range sources {
		if !timeline.ValidKind(source.Key) || known[source.Key] {
			return nil, fault.New(fault.Configuration, "", "invalid or duplicate timeline source")
		}
		known[source.Key] = true
		found, err := source.Entries(ctx, request)
		if err != nil {
			return nil, err
		}
		if len(found) > request.Limit || slices.ContainsFunc(found, func(entry timeline.Entry) bool { return !belongs(source, &entry) }) {
			return nil, fault.New(fault.Configuration, "", "timeline source returned an invalid page")
		}
		entries = append(entries, slices.DeleteFunc(found, func(entry timeline.Entry) bool { return !after(request, &entry) })...)
	}
	return arranged(entries), nil
}

func arranged(entries []timeline.Entry) []timeline.Entry {
	slices.SortFunc(entries, func(left, right timeline.Entry) int {
		return cmp.Or(right.OccurredAt.Compare(left.OccurredAt), strings.Compare(right.ID, left.ID))
	})
	return slices.CompactFunc(entries, func(left, right timeline.Entry) bool { return left.ID == right.ID })
}

func belongs(source *timeline.Source, entry *timeline.Entry) bool {
	return strings.HasPrefix(entry.ID, source.Key+":") && len(entry.ID) <= longestID && entryID.MatchString(entry.ID) &&
		(source.Key == otherEvents || slices.ContainsFunc(source.Kinds, func(kind timeline.Kind) bool { return kind.Key == entry.Kind }))
}

func after(request *timeline.Request, entry *timeline.Entry) bool {
	if !request.Wants(entry.Kind) {
		return false
	}
	cursor := request.Cursor
	return cursor == nil || entry.OccurredAt.Before(cursor.At) || entry.OccurredAt.Equal(cursor.At) && entry.ID < cursor.Item
}

func mask(ctx context.Context, entries []timeline.Entry) error {
	scope, err := access.From(ctx)
	if err != nil || fields.Unrestricted(scope) {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	for index := range entries {
		metadata, isEvent := entries[index].Metadata.(*timeline.EventMetadata)
		if !isEvent {
			continue
		}
		entity := registry.Find(metadata.RecordType)
		if entity == nil {
			continue
		}
		policy, err := fields.PolicyFor(ctx, scope, entity)
		if err != nil {
			return err
		}
		if metadata.Payload, err = policy.MaskEvent(metadata.Type, metadata.Payload); err != nil {
			return err
		}
	}
	return nil
}

package timeline

import (
	"context"
	"slices"

	"aphel/change"
	"aphel/contracts/timeline"
	"aphel/database"
	"aphel/field"
	"aphel/files"
	"aphel/module"
	"aphel/records"
	"aphel/tenant"
)

var events = &timeline.Source{Key: otherEvents, Kinds: []timeline.Kind{
	{Key: "attachment", Labels: field.Localized("Files", "Arquivos"), Events: []string{files.EventAttached, files.EventDetached}},
	{Key: recordChange, Labels: field.Localized("Changes", "Alterações")},
	{Key: otherEvents, Labels: field.Localized("Other events", "Outros eventos")},
}}

func init() { events.Entries = eventEntries }

func matches(s *database.Statement, kind timeline.Kind) {
	s.Add("(FALSE")
	if len(kind.Events) > 0 {
		s.Add(" OR e.event_type IN ").AddList(kind.Events)
	}
	for _, prefix := range kind.Prefixes {
		s.Add(" OR LEFT(e.event_type, ?) = ?", len(prefix), prefix)
	}
	s.Add(")")
}

func wantedKinds(s *database.Statement, kinds []timeline.Kind, request *timeline.Request) {
	s.Add(" AND (FALSE")
	for _, kind := range kinds {
		switch {
		case !request.Wants(kind.Key):
		case kind.Key == otherEvents:
			s.Add(" OR NOT (FALSE")
			for _, known := range kinds {
				if known.Key != otherEvents && selectsEvents(known) {
					matches(s.Add(" OR "), known)
				}
			}
			s.Add(")")
		case selectsEvents(kind):
			matches(s.Add(" OR "), kind)
		}
	}
	s.Add(")")
}

func eventEntries(ctx context.Context, request *timeline.Request) ([]timeline.Entry, error) {
	kinds, err := catalog(ctx)
	if err != nil || !slices.ContainsFunc(kinds, func(kind timeline.Kind) bool {
		return request.Wants(kind.Key) && (kind.Key == otherEvents || selectsEvents(kind))
	}) {
		return nil, err
	}
	extensions, err := module.AllExtensions[*timeline.EventExtension](ctx)
	if err != nil {
		return nil, err
	}
	statement, err := selection(ctx, request, kinds, extensions)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := database.Select(ctx, db, scan, statement)
	if err != nil {
		return nil, err
	}
	for index := range entries {
		entries[index].Kind = kindOfEvent(entries[index].Title, kinds)
	}
	if err := nameLinked(ctx, request.Subject, entries); err != nil {
		return nil, err
	}
	for _, extension := range extensions {
		if extension.Enrich == nil {
			continue
		}
		if err := extension.Enrich(ctx, entries); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

func selection(ctx context.Context, request *timeline.Request, kinds []timeline.Kind, extensions []*timeline.EventExtension) (*database.Statement, error) {
	scopes, err := module.Extensions[timeline.EventScope](ctx)
	if err != nil {
		return nil, err
	}
	hidden, err := hiddenPrefixes(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT e.id, e.event_type, e.record_type, e.record_id, e.payload, e.occurred_at, e.actor_type, e.actor_id, u.display_name "+
		"FROM domain_events e LEFT JOIN users u ON e.actor_type = 'user' AND u.id = e.actor_id WHERE ((e.record_type = ? AND e.record_id = ?)",
		request.Subject.Type, request.Subject.ID)
	for _, scope := range scopes {
		if err := scope(ctx, statement, request.Subject); err != nil {
			return nil, err
		}
	}
	statement.Add(")")
	for _, prefix := range hidden {
		statement.Add(" AND LEFT(e.event_type, ?) <> ?", len(prefix), prefix)
	}
	for _, extension := range extensions {
		if extension.Restrict == nil {
			continue
		}
		if err := extension.Restrict(ctx, statement, request); err != nil {
			return nil, err
		}
	}
	wantedKinds(statement, kinds, request)
	request.Cursor.Before(statement, "e.occurred_at", "e.id", otherEvents+":")
	return statement.Add(" ORDER BY e.occurred_at DESC, e.id DESC LIMIT ?", request.Limit), nil
}

func scan(row database.Row) (entry timeline.Entry, err error) {
	metadata := &timeline.EventMetadata{}
	var payload []byte
	var name *string
	err = row.Scan(&metadata.EventID, &metadata.Type, &metadata.RecordType, &metadata.RecordID, &payload, &entry.OccurredAt,
		&metadata.Actor.Kind, &metadata.Actor.ID, &name)
	metadata.Payload = payload
	entry.ID, entry.Title, entry.Metadata = otherEvents+":"+metadata.EventID, metadata.Type, metadata
	if metadata.Actor.ID != nil && name != nil {
		entry.Actor = &files.User{ID: *metadata.Actor.ID, Name: *name}
	}
	return entry, err
}

func nameLinked(ctx context.Context, subject change.Ref, entries []timeline.Entry) error {
	linked := map[string][]string{}
	for index := range entries {
		metadata := entries[index].Metadata.(*timeline.EventMetadata)
		if metadata.RecordType == subject.Type && metadata.RecordID == subject.ID {
			continue
		}
		entries[index].Record = &timeline.LinkedRecord{Type: metadata.RecordType, ID: metadata.RecordID}
		if !slices.Contains(linked[metadata.RecordType], metadata.RecordID) {
			linked[metadata.RecordType] = append(linked[metadata.RecordType], metadata.RecordID)
		}
	}
	for kind, ids := range linked {
		labels, err := records.Labels(ctx, kind, ids)
		if err != nil {
			return err
		}
		for index := range entries {
			if record := entries[index].Record; record != nil && record.Type == kind {
				record.Title = labels[record.ID].Title
			}
		}
	}
	return nil
}

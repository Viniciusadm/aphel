package objects

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	invalidRecord = "invalid record"
	mostLinks     = 100
	taken         = "the linked record already has a record in this relationship"
)

func NotFound() error {
	return fault.New(fault.NotFound, "custom_object_not_found", "custom object was not found")
}

func missing() error {
	return fault.New(fault.NotFound, "custom_record_not_found", "record was not found")
}

func kindOf(object *Object, schema *Schema) *records.Kind {
	return &records.Kind{
		Invalid: invalidRecord, Together: true,
		Missing: missing,
		Stamped: true,
		Moment:  clock.Offset,
		Show:    show,
		Body: func(entity *record.Entity, content json.RawMessage) (*records.Input, error) {
			var request CustomRecordRequest
			err := payload.DecodeValues(content, &request, "field values")
			return request.input(entity), err
		},
		Prepare: func(ctx context.Context, tx *database.Tx, draft *record.Draft, problems *fault.Problems) (record.WriteHook, error) {
			if draft.Mode == record.Updating {
				if len(draft.Links) > 0 {
					problems.Check("relations", "use the relation endpoints to link or unlink records of an existing record")
				}
				return nil, nil
			}
			linking := &linking{relationships: schema.Relationships, kind: object.RecordType(), problems: problems}
			links, err := linking.links(ctx, tx, draft.Links)
			if err != nil {
				return nil, err
			}
			return links.store, nil
		},
		Columns: func(ctx context.Context, draft *record.Draft, custom []change.Field) map[string]any {
			return columns(ctx, object, draft, custom)
		},
		Payload: func(verb string, write *record.Write) any { return payloadOf(object, verb, write) },
	}
}

func titleOf(value any) string {
	if value == nil {
		return ""
	}
	switch value.(type) {
	case []any, map[string]any:
		return ""
	}
	title := []rune(strings.TrimSpace(fmt.Sprint(value)))
	return string(title[:min(len(title), longestTitle)])
}

func columns(ctx context.Context, object *Object, draft *record.Draft, custom []change.Field) map[string]any {
	known := map[string]any{titleField: ""}
	if draft.Before != nil {
		known[titleField] = draft.Before.Values[titleField]
	}
	for _, changed := range custom {
		if changed.Field == fields.CustomPath(object.TitleKey) {
			known[titleField] = titleOf(changed.New)
		}
	}
	if draft.Mode == record.Updating {
		return known
	}
	now := clock.Now()
	known["object_id"], known["created_by"] = object.ID, records.Creator(ctx)
	known["created_at"], known["updated_at"] = now, now
	return known
}

func payloadOf(object *Object, verb string, write *record.Write) any {
	switch verb {
	case "created":
		return map[string]any{"object": object.Key, titleField: write.Values[titleField], ownerField: write.Values[ownerField]}
	case "updated":
		return nil
	}
	return map[string]any{titleField: write.Values[titleField]}
}

package change

import (
	"context"
	"encoding/json"
	"time"

	"aphel/database"
)

type Event struct {
	ID         string
	Type       string
	Record     *Ref
	Actor      Actor
	Payload    json.RawMessage
	Execution  *Execution
	Causation  *Causation
	Origin     *Origin
	OccurredAt time.Time
}

const EventColumns = "id, event_type, record_type, record_id, actor_type, actor_id, payload, execution, causation, origin_type, origin_id, occurred_at"

func ScanEvent(row database.Row) (Event, error) {
	var found Event
	var kind, id, origin, originID *string
	var execution database.Stored[*Execution]
	var causation database.Stored[*Causation]
	err := row.Scan(&found.ID, &found.Type, &kind, &id, &found.Actor.Kind, &found.Actor.ID, &found.Payload, &execution, &causation, &origin, &originID, &found.OccurredAt)
	if kind != nil && id != nil {
		found.Record = &Ref{*kind, *id}
	}
	if origin != nil {
		found.Origin = &Origin{*origin, originID}
	}
	found.Execution, found.Causation = execution.Value, causation.Value
	return found, err
}

func FindEvent(ctx context.Context, q database.Querier, id string) (*Event, error) {
	return database.First(ctx, q, ScanEvent, "SELECT "+EventColumns+" FROM domain_events WHERE id = ?", id)
}

package dashboard

import (
	"context"

	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/database"
	"aphel/files"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

func scanEvent(row database.Row) (*Event, error) {
	event := &Event{}
	var kind, id, actor, name *string
	var payload []byte
	if err := row.Scan(&event.ID, &event.Type, &kind, &id, &payload, &event.at, &actor, &name); err != nil {
		return nil, err
	}
	event.OccurredAt, event.Payload = clock.Micros(event.at), payload
	if kind != nil && id != nil {
		event.link = &dashboard.Target{RecordType: *kind, RecordID: *id}
	}
	if actor != nil && name != nil {
		event.Actor = &files.User{ID: *actor, Name: *name}
	}
	return event, nil
}

func selectEvents(ctx context.Context, request *eventsRequest, readable []*record.Entity, owners map[string]dashboard.EventScope) ([]*Event, error) {
	s := database.NewStatement("SELECT e.id, e.event_type, e.record_type, e.record_id, e.payload, e.occurred_at, u.id, u.display_name " +
		"FROM domain_events e LEFT JOIN users u ON e.actor_type = 'user' AND u.id = e.actor_id WHERE (FALSE")
	plans := make([]*query.Plan, len(readable))
	for index, entity := range readable {
		plan, err := query.Reaching(ctx, entity, entity.Read)
		if err != nil {
			return nil, err
		}
		plans[index] = plan
		if owners[entity.Type] == nil {
			s.Add(" OR (e.record_type = ? AND e.record_id IN (", entity.Type).Append(plan.IDs()).Add("))")
		}
	}
	for _, owner := range owners {
		if err := owner.Restrict(ctx, s, plans); err != nil {
			return nil, err
		}
	}
	s.Add(")")
	exclusions, err := module.Extensions[dashboard.EventExclusion](ctx)
	if err != nil {
		return nil, err
	}
	for _, exclusion := range exclusions {
		exclusion.Exclude(s)
	}
	request.narrow(s)
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, scanEvent, s.Add(" ORDER BY e.occurred_at DESC, e.id DESC LIMIT ?", request.limit))
}

func (r *eventsRequest) narrow(s *database.Statement) {
	switch {
	case r.actors != nil && len(r.actors) == 0:
		s.Add(" AND FALSE")
	case r.actors != nil:
		s.Add(" AND e.actor_type = 'user' AND e.actor_id IN ").AddList(r.actors)
	}
	if r.since != nil {
		s.Add(" AND e.occurred_at >= ?", *r.since)
	}
	if r.recordType != nil {
		s.Add(" AND e.record_type = ?", *r.recordType)
	}
	if r.before != nil {
		s.Add(" AND (e.occurred_at < ? OR (e.occurred_at = ? AND e.id < ?))", r.before.at, r.before.at, r.before.id)
	}
}

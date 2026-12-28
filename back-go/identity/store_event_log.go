package identity

import (
	"context"
	"slices"

	"aphel/database"
	"aphel/httpapi"
	"aphel/tenant"
)

func (f eventFilter) apply(statement *database.Statement) *database.Statement {
	statement.Add(" WHERE TRUE")
	if f.userID != nil {
		statement.Add(" AND e.user_id = ?", *f.userID)
	}
	if len(f.kinds) > 0 {
		statement.Add(" AND e.kind IN ").AddList(f.kinds)
	}
	return statement.AddPeriod("e.occurred_at", f.period.From, f.period.To)
}

func listEvents(ctx context.Context, filter eventFilter, page httpapi.Page) (found []loggedEvent, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	counted, err := database.SelectFirst(ctx, db, database.Value[int], filter.apply(database.NewStatement("SELECT COUNT(*) FROM security_events e")))
	if err != nil {
		return nil, 0, err
	}
	found, err = database.Select(ctx, db, scanEvent, filter.apply(database.NewStatement(
		"SELECT e.id, e.kind, e.user_id, e.ip, e.user_agent, e.metadata, e.occurred_at, u.display_name, u.email FROM security_events e LEFT JOIN users u ON u.id = e.user_id")).
		Add(" ORDER BY e.occurred_at DESC, e.id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	found = slices.DeleteFunc(found, func(event loggedEvent) bool { return !slices.Contains(securityKinds, event.Kind) })
	return append([]loggedEvent{}, found...), *counted, err
}

func scanEvent(row database.Row) (found loggedEvent, err error) {
	var userID, name, email *string
	var metadata database.Stored[map[string]any]
	err = row.Scan(&found.ID, &found.Kind, &userID, &found.IP, &found.Agent, &metadata, &found.OccurredAt, &name, &email)
	if userID != nil && email != nil {
		found.User = &eventUser{ID: *userID, Email: *email}
		if name != nil {
			found.User.Name = *name
		}
	}
	if found.Metadata = metadata.Value; found.Metadata == nil {
		found.Metadata = map[string]any{}
	}
	delete(found.Metadata, "device_key")
	found.Device = describeAgent(found.Agent)
	return found, err
}

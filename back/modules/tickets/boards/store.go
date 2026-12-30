package boards

import (
	"context"
	"time"

	"aphel/database"
	"aphel/tenant"
)

type row struct {
	id       string
	number   int64
	team     *string
	owner    *string
	service  *string
	stage    *string
	priority *string
	subject  string
	channel  string
	company  *string
	kind     string
	at       time.Time
}

func rowsOf(ctx context.Context, ids []string) (map[string]*row, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.Select(ctx, db, func(scanned database.Row) (read row, err error) {
		return read, scanned.Scan(&read.id, &read.number, &read.team, &read.owner, &read.service, &read.stage, &read.priority, &read.subject, &read.channel, &read.company, &read.kind, &read.at)
	}, database.NewStatement("SELECT id, number, team_id, owner_id, service_id, stage_id, priority, subject, channel, organization_id, kind, created_at "+
		"FROM tickets WHERE deleted_at IS NULL AND id IN ").AddList(ids))
	known := make(map[string]*row, len(found))
	for index := range found {
		known[found[index].id] = &found[index]
	}
	return known, err
}

type counted struct {
	id    string
	count int64
}

func openChildren(ctx context.Context, parents []string) (map[string]int64, error) {
	if len(parents) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.Select(ctx, db, func(row database.Row) (read counted, err error) {
		return read, row.Scan(&read.id, &read.count)
	}, database.NewStatement("SELECT parent_id, COUNT(*) FROM tickets WHERE deleted_at IS NULL AND resolved_at IS NULL AND closed_at IS NULL AND parent_id IN ").
		AddList(parents).Add(" GROUP BY parent_id"))
	waiting := make(map[string]int64, len(found))
	for _, child := range found {
		waiting[child.id] = child.count
	}
	return waiting, err
}

func namesIn(ctx context.Context, statement string, ids []string) (map[string]string, error) {
	names := map[string]string{}
	if len(ids) == 0 {
		return names, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	_, err = database.Select(ctx, db, func(row database.Row) (none struct{}, err error) {
		var id, name string
		err = row.Scan(&id, &name)
		names[id] = name
		return none, err
	}, database.NewStatement(statement).AddList(ids))
	return names, err
}

func teamNames(ctx context.Context, ids []string) (map[string]string, error) {
	return namesIn(ctx, "SELECT id, name FROM teams WHERE id IN ", ids)
}

func ownerNames(ctx context.Context, ids []string) (map[string]string, error) {
	return namesIn(ctx, "SELECT id, display_name FROM users WHERE status IN ('active', 'deactivated') AND id IN ", ids)
}

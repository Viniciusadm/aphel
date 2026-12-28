package automations

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/database"
	"aphel/httpapi"
	"aphel/modules/automations/flow"
	"aphel/system"
	"aphel/table"
	"aphel/tenant"
)

type version struct {
	ID           string                 `db:"id,key" json:"id"`
	AutomationID string                 `db:"automation_id" json:"-"`
	Number       int                    `db:"version" json:"version"`
	Name         string                 `db:"name" json:"name"`
	RecordType   string                 `db:"record_type" json:"record_type"`
	TriggerType  string                 `db:"trigger_type" json:"-"`
	Trigger      automation.TriggerSpec `db:"trigger" json:"trigger"`
	Definition   flow.Definition        `db:"definition" json:"definition"`
	PublishedBy  *string                `db:"published_by" json:"published_by"`
	PublishedAt  clock.Moment           `db:"published_at" json:"published_at"`
}

type published struct {
	Automation
	version version
}

const (
	liveVersion = " FROM automations JOIN automation_versions ON automation_versions.automation_id = automations.id AND automation_versions.version = automations.version"
	whenActive  = " WHERE automations.status = 'active'"
)

var (
	automationRows = table.New[Automation]("automations")
	versionRows    = table.New[version]("automation_versions")
)

func findAutomation(ctx context.Context, id string) (*Automation, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return automationRows.Find(ctx, db, id)
}

func keyTaken(ctx context.Context, key string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT id FROM automations WHERE `key` = ?", key)
	return found != nil, err
}

func countAutomations(ctx context.Context) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM automations")
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func (q *listQuery) apply(s *database.Statement) *database.Statement {
	s.Add(" WHERE 1 = 1")
	if q.Status != nil {
		s.Add(" AND automations.status = ?", *q.Status)
	}
	if kind := httpapi.Trimmed(q.RecordType); kind != "" {
		s.Add(" AND automations.record_type = ?", kind)
	}
	if search := httpapi.Trimmed(q.Search); search != "" {
		s.Add(" AND (").AddLike("automations.name", search).Add(" OR ").AddLike("automations.`key`", search).Add(")")
	}
	return s
}

func findPage(ctx context.Context, wanted listQuery, page httpapi.Page) ([]Automation, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], wanted.apply(database.NewStatement("SELECT COUNT(*) FROM automations")))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := automationRows.Where(ctx, db, wanted.apply(database.NewStatement("")).
		Add(" ORDER BY automations.name, automations.id LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func allAutomations(ctx context.Context) ([]Automation, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return automationRows.Select(ctx, db, "ORDER BY automations.`key`")
}

func findVersion(ctx context.Context, id string, number int) (*version, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return versionRows.First(ctx, db, "WHERE automation_id = ? AND version = ?", id, number)
}

func versionsOf(ctx context.Context, id string) ([]version, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return versionRows.Select(ctx, db, "WHERE automation_id = ? ORDER BY version DESC", id)
}

func activePairs(ctx context.Context) ([][2]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found [2]string, err error) {
		return found, row.Scan(&found[0], &found[1])
	}, "SELECT DISTINCT automation_versions.record_type, automation_versions.trigger_type"+liveVersion+whenActive)
}

func findPublished(ctx context.Context, rest string, arguments ...any) ([]published, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found published, err error) {
		return found, row.Scan(append(automationRows.Targets(&found.Automation), versionRows.Targets(&found.version)...)...)
	}, "SELECT "+automationRows.Columns()+", "+versionRows.Columns()+liveVersion+rest, arguments...)
}

func activeFor(ctx context.Context, recordType, trigger string) ([]published, error) {
	return findPublished(ctx, whenActive+" AND automation_versions.record_type = ? AND automation_versions.trigger_type = ? ORDER BY automations.id", recordType, trigger)
}

func timed(ctx context.Context, limit int) ([]published, error) {
	return findPublished(ctx, " LEFT JOIN automation_time_cursors c ON c.automation_id = automations.id"+whenActive+
		" AND automation_versions.trigger_type LIKE 'time.%' ORDER BY (c.swept_at IS NOT NULL), c.swept_at, automations.id LIMIT ?", limit)
}

func namesOf(ctx context.Context, ids []string) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	_, err = database.Select(ctx, db, func(row database.Row) (struct{}, error) {
		var id, name string
		err := row.Scan(&id, &name)
		names[id] = name
		return struct{}{}, err
	}, database.NewStatement("SELECT id, name FROM automations WHERE id IN ").AddList(ids))
	return names, err
}

func failures(ctx context.Context, since time.Time, limit int) ([]system.Failure, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (system.Failure, error) {
		var id, kind string
		var problem *string
		var at time.Time
		err := row.Scan(&id, &kind, &problem, &at)
		return system.NewFailure(system.Automation, id, kind, problem, nil, at), err
	}, "SELECT automation_id, trigger_type, error, COALESCE(finished_at, started_at) FROM automation_runs "+
		"WHERE status = 'failed' AND started_at >= ? ORDER BY started_at DESC LIMIT ?", since, limit)
}

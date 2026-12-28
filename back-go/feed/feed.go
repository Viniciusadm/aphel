package feed

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"
)

const (
	pruneKind     = "record_changes.prune"
	pruneBatch    = "DELETE FROM record_changes WHERE created_at < UTC_TIMESTAMP(6) - INTERVAL 24 HOUR LIMIT ?"
	mostFields    = 100
	largestPage   = 500
	mostPrefixes  = 10
	longestPrefix = 100
	prefixLetters = "abcdefghijklmnopqrstuvwxyz0123456789._"
	momentLayout  = "2006-01-02T15:04:05.000000Z"
)

var (
	Consumer = outbox.Consumer{Name: "kernel.record_changes", Accepts: func(string) bool { return true }, Consume: keep}
	Schedule = jobs.Schedule{Kind: pruneKind, Cron: "0 20 * * * *", MaxAttempts: 1}
)

type Change struct {
	Seq        uint64   `json:"seq"`
	Type       string   `json:"event_type"`
	RecordType *string  `json:"record_type"`
	RecordID   *string  `json:"record_id"`
	Fields     []string `json:"fields"`
	OccurredAt string   `json:"occurred_at"`
}

type Changes struct {
	Data  []Change `json:"data"`
	Next  uint64   `json:"next"`
	Reset bool     `json:"reset"`
}

type filter struct {
	recordTypes []string
	prefixes    []string
	userID      string
}

func Prune(ctx context.Context, _ jobs.Reserved) error { return jobs.Purge(ctx, pruneBatch) }

func keep(ctx context.Context, event change.Event) error {
	var payload struct {
		Audience any `json:"audience_user_id"`
		Changes  []struct {
			Field any `json:"field"`
		} `json:"changes"`
	}
	if json.Unmarshal(event.Payload, &payload) != nil {
		payload.Changes = nil
	}
	fields := []string{}
	for _, changed := range payload.Changes {
		if name, ok := changed.Field.(string); ok && len(fields) < mostFields {
			fields = append(fields, name)
		}
	}
	var audience *string
	if written, ok := payload.Audience.(string); ok {
		if _, valid := clock.ParseID(written); valid {
			audience = &written
		}
	}
	var kind, id *string
	if event.Record != nil {
		kind, id = &event.Record.Type, &event.Record.ID
	}
	described, err := database.JSON(fields)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT IGNORE INTO record_changes (event_id, event_type, record_type, record_id, audience_user_id, fields, occurred_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		event.ID, event.Type, kind, id, audience, described, event.OccurredAt)
	return err
}

func newFilter(ctx context.Context, recordTypes, events *string) (filter, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return filter{}, err
	}
	wanted := filter{listed(recordTypes), listed(events), scope.UserID}
	invalid := func(prefix string) bool {
		return len(prefix) > longestPrefix || strings.Trim(prefix, prefixLetters) != ""
	}
	if len(wanted.prefixes) > mostPrefixes || slices.ContainsFunc(wanted.prefixes, invalid) {
		return filter{}, fault.Newf(fault.Validation, "", "events must be at most %d lowercase event type prefixes", mostPrefixes)
	}
	return wanted, nil
}

func listed(written *string) []string {
	if written == nil {
		return nil
	}
	var values []string
	for part := range strings.SplitSeq(*written, ",") {
		if part = strings.TrimSpace(part); part != "" {
			values = append(values, part)
		}
	}
	return values
}

func (f filter) apply(s *database.Statement) *database.Statement {
	s.Add(" AND (audience_user_id IS NULL OR audience_user_id = ?)", f.userID)
	if len(f.recordTypes)+len(f.prefixes) == 0 {
		return s
	}
	s.Add(" AND (FALSE")
	if len(f.recordTypes) > 0 {
		s.Add(" OR record_type IN ").AddList(f.recordTypes)
	}
	for _, prefix := range f.prefixes {
		s.Add(" OR event_type LIKE ?", strings.ReplaceAll(prefix, "_", `\_`)+"%")
	}
	return s.Add(")")
}

func latest(ctx context.Context) (uint64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	seq, err := database.First(ctx, db, database.Value[uint64], "SELECT COALESCE(MAX(seq), 0) FROM record_changes")
	if err != nil {
		return 0, err
	}
	return *seq, nil
}

func after(ctx context.Context, wanted filter, since uint64, limit int) (*Changes, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	page := &Changes{Data: []Change{}, Next: since}
	if since > 0 {
		oldest, err := database.SelectFirst(ctx, db, database.Value[*uint64], wanted.apply(database.NewStatement("SELECT MIN(seq) FROM record_changes WHERE TRUE")))
		if err != nil {
			return nil, err
		}
		page.Reset = *oldest != nil && **oldest > since+1
	}
	statement := wanted.apply(database.NewStatement("SELECT seq, event_type, record_type, record_id, fields, occurred_at FROM record_changes WHERE seq > ?", since))
	rows, err := database.Select(ctx, db, scanChange, statement.Add(" ORDER BY seq LIMIT ?", max(1, min(limit, largestPage))))
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		page.Next = rows[len(rows)-1].Seq
	}
	visible, err := visibleRecords(ctx, rows)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.RecordType == nil || visible[*row.RecordType].allows(row.RecordID) {
			page.Data = append(page.Data, row)
		}
	}
	return page, nil
}

func scanChange(row database.Row) (Change, error) {
	var found Change
	var fields database.Stored[[]string]
	var occurred time.Time
	err := row.Scan(&found.Seq, &found.Type, &found.RecordType, &found.RecordID, &fields, &occurred)
	found.Fields, found.OccurredAt = fields.Value, occurred.UTC().Format(momentLayout)
	return found, err
}

type visibility struct {
	all bool
	ids map[string]bool
}

func (v visibility) allows(id *string) bool { return v.all || id != nil && v.ids[*id] }

func visibleRecords(ctx context.Context, rows []Change) (map[string]visibility, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	ids := map[string][]string{}
	for _, row := range rows {
		if row.RecordType != nil && row.RecordID != nil {
			ids[*row.RecordType] = append(ids[*row.RecordType], *row.RecordID)
		}
	}
	known := map[string]visibility{}
	for kind, wanted := range ids {
		entity, enabled, err := module.EnabledEntity(ctx, kind)
		if err != nil {
			return nil, err
		}
		if !enabled || !scope.Has(entity.Read) {
			continue
		}
		if known[kind], err = visibleOf(ctx, scope, entity, wanted); err != nil {
			return nil, err
		}
	}
	return known, nil
}

func visibleOf(ctx context.Context, scope *access.Scope, entity *record.Entity, ids []string) (visibility, error) {
	if reach, _ := scope.ReachOf(entity.Read); reach == access.Organization {
		return visibility{all: true}, nil
	}
	slices.Sort(ids)
	found, err := query.Allowed(ctx, entity, entity.Read, slices.Compact(ids))
	allowed := visibility{ids: map[string]bool{}}
	for _, id := range found {
		allowed.ids[id] = true
	}
	return allowed, err
}

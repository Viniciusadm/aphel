package staged_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/migrate"
	"aphel/module"
	"aphel/record"
	"aphel/staged"
	"aphel/tenant"
)

const setup = "CREATE TABLE orders (id CHAR(36) PRIMARY KEY, name VARCHAR(50) NOT NULL, owner_id CHAR(36), pipeline_id CHAR(36), stage_id CHAR(36), " +
	"stage_entered_at DATETIME(6), deleted_at DATETIME(6), updated_at DATETIME(6) NOT NULL DEFAULT '2020-01-01');" +
	"INSERT INTO orders (id, name, owner_id, pipeline_id, stage_id, deleted_at) VALUES ('o1', '1', 'ana', 'p', 'new', NULL), ('o2', '2', 'bia', 'p', 'new', NULL), " +
	"('o3', '3', 'ana', 'p', 'new', '2020-01-01'), ('o4', '4', 'ana', 'p', 'won', NULL), ('o5', '5', 'ana', 'q', 'far', NULL), ('o6', '6', 'ana', 'p', NULL, NULL);"

var orders = staged.Table{Kind: "order"}

type stage struct {
	*testing.T
	db   *database.DB
	base context.Context
}

func orderEntity() *record.Entity {
	text := func(key string) record.Field { return record.Field{Key: key, Type: field.Text} }
	return &record.Entity{
		Type: "order", Table: "orders", OwnerColumn: "owner_id", DeletedColumn: "deleted_at", Read: "order.read",
		Traits: record.Traits{workflow.Staged: true},
		Fields: []record.Field{text("name"), text("pipeline_id"), text("stage_id"), {Key: "stage_entered_at", Type: field.DateTime}},
	}
}

func open(t *testing.T) *stage {
	t.Helper()
	db := databasetest.Open(t)
	plain := &record.Entity{Type: "note", Table: "notes", Read: "note.read", Fields: []record.Field{{Key: "text", Type: field.Text}}}
	app, err := module.NewApp(module.Module{Key: "orders", Required: true, Entities: []*record.Entity{orderEntity(), plain}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := module.With(tenant.With(t.Context(), tenant.New("t", db)), app)
	if err := migrate.Apply(ctx, db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	if err := db.Session(ctx, func(session *database.Session) error { return session.Script(ctx, setup) }); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return fields.Seed(ctx, tx, app.Records().All(), []string{"orders"})
	}); err != nil {
		t.Fatal(err)
	}
	return &stage{t, db, ctx}
}

func (s *stage) as(grants ...access.Grant) context.Context {
	return access.With(s.base, access.NewScope("ana", "member", grants))
}

func (s *stage) column(statement string, arguments ...any) []string {
	s.Helper()
	found, err := database.All(s.base, s.db, database.Value[string], statement, arguments...)
	if err != nil {
		s.Fatal(err)
	}
	return found
}

func TestRecordsInStages(t *testing.T) {
	s := open(t)
	t.Run("are counted for who sees them", func(t *testing.T) { countsFollowTheReader(&stage{t, s.db, s.base}) })
	t.Run("are used even when deleted", func(t *testing.T) { usageIncludesTheDeleted(&stage{t, s.db, s.base}) })
	t.Run("move together", func(t *testing.T) { recordsMoveTogether(&stage{t, s.db, s.base}) })
}

func countsFollowTheReader(s *stage) {
	stages := []workflow.PipelineStage{{ID: "new", PipelineID: "p"}, {ID: "won", PipelineID: "p"}}
	for name, one := range map[string]struct {
		ctx    context.Context
		counts map[string]int
	}{
		"her own":            {s.as(access.Grant{Permission: "order.read", Reach: access.Own}), map[string]int{"new": 1, "won": 1}},
		"every one":          {s.as(access.Grant{Permission: "order.read", Reach: access.Organization}), map[string]int{"new": 2, "won": 1}},
		"without permission": {s.as(), nil},
	} {
		if found, err := orders.Counts(one.ctx, stages); err != nil || !maps.Equal(found, one.counts) {
			s.Errorf("%s: %v, %v", name, found, err)
		}
	}
	if found, err := orders.Counts(s.as(), nil); err != nil || found != nil {
		s.Errorf("without stages: %v, %v", found, err)
	}
	hidden := "INSERT INTO roles (id, `key`, name) VALUES ('role', 'member', 'Member'); INSERT INTO field_permissions (role_id, field_id, record_type, access) " +
		"SELECT 'role', id, record_type, 'hidden' FROM field_definitions WHERE record_type = 'order' AND `key` = 'stage_id'"
	if err := s.db.Session(s.base, func(session *database.Session) error { return session.Script(s.base, hidden) }); err != nil {
		s.Fatal(err)
	}
	fields.Changed(s.base)
	if found, err := orders.Counts(s.as(access.Grant{Permission: "order.read", Reach: access.Organization}), stages); err != nil || len(found) != 0 {
		s.Errorf("who cannot see the stage counted %v, %v", found, err)
	}
}

func usageIncludesTheDeleted(s *stage) {
	for name, one := range map[string]struct {
		pipeline string
		stages   []string
		usage    map[string]workflow.Usage
	}{
		"a pipeline": {"p", []string{"far"}, map[string]workflow.Usage{"new": {Total: 3, Active: 2}, "won": {Total: 1, Active: 1}, "": {Total: 1, Active: 1}}},
		"stages":     {"", []string{"far", "won", "empty"}, map[string]workflow.Usage{"far": {Total: 1, Active: 1}, "won": {Total: 1, Active: 1}}},
		"nothing":    {"", nil, nil},
	} {
		if found, err := orders.Usage(s.base, one.pipeline, one.stages); err != nil || !maps.Equal(found, one.usage) {
			s.Errorf("%s: %v, %v", name, found, err)
		}
	}
	for id, expected := range map[string]*workflow.Location{"o1": {PipelineID: "p", StageID: "new"}, "o3": nil, "o6": nil, "nothing": nil} {
		if found, err := orders.Location(s.base, id); err != nil || (found == nil) != (expected == nil) || found != nil && *found != *expected {
			s.Errorf("%s is at %+v, %v", id, found, err)
		}
	}
	if _, err := (staged.Table{Kind: "note"}).Usage(s.base, "p", nil); err == nil {
		s.Error("a record without stages was accepted")
	}
}

func recordsMoveTogether(s *stage) {
	from, to := workflow.Ref{ID: "new", Name: "New"}, workflow.Ref{ID: "far", Name: "Far"}
	movement := workflow.Movement{From: from, To: to, TargetPipeline: "q", Pipelines: &[2]workflow.Ref{{ID: "p", Name: "P"}, {ID: "q", Name: "Q"}}}
	move := func(ctx context.Context, after error) (moved int, err error) {
		err = s.db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			if moved, err = orders.Move(ctx, tx, movement); err != nil {
				return err
			}
			return after
		})
		return moved, err
	}
	if _, err := move(s.as(access.Grant{Permission: "order.read", Reach: access.Organization}), nil); !fault.Is(err, access.CodePermissionDenied) {
		s.Errorf("without managing settings: %v", err)
	}
	manager := s.as(access.Grant{Permission: access.SettingsManage, Reach: access.Organization})
	refusal := errors.New("refused")
	if _, err := move(manager, refusal); !errors.Is(err, refusal) {
		s.Errorf("got %v", err)
	}
	if left := s.column("SELECT id FROM orders WHERE stage_id = 'new' ORDER BY id"); !slices.Equal(left, []string{"o1", "o2", "o3"}) {
		s.Errorf("a refused movement left %v", left)
	}
	started := clock.Now()
	if moved, err := move(manager, nil); err != nil || moved != 3 {
		s.Fatalf("moved %d, %v", moved, err)
	}
	if found := s.column("SELECT id FROM orders WHERE stage_id = 'far' AND pipeline_id = 'q' AND stage_entered_at >= ? AND updated_at >= ? ORDER BY id", started, started); !slices.Equal(found, []string{"o1", "o2", "o3"}) {
		s.Errorf("moved %v", found)
	}
	if found := s.column("SELECT CONCAT(record_id, ' ', event_type) FROM domain_events ORDER BY record_id, event_type"); !slices.Equal(found,
		[]string{"o1 order.pipeline_changed", "o1 order.stage_changed", "o2 order.pipeline_changed", "o2 order.stage_changed"}) {
		s.Errorf("events %v", found)
	}
	if audited := s.column("SELECT DISTINCT action FROM audit_logs"); !slices.Equal(audited, []string{"order.stage_changed"}) {
		s.Errorf("audited %v", audited)
	}
	var payload struct{ From, To workflow.Ref }
	written := s.column("SELECT payload FROM domain_events WHERE record_id = 'o1' AND event_type = 'order.stage_changed'")
	if err := json.Unmarshal([]byte(written[0]), &payload); err != nil || payload.From.ID != "new" || payload.To.ID != "far" {
		s.Errorf("the event says %s", written[0])
	}
	if moved, err := move(manager, nil); err != nil || moved != 0 {
		s.Errorf("an empty stage moved %d, %v", moved, err)
	}
}

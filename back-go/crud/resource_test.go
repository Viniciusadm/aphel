package crud_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/fault"
	"aphel/migrate"
	"aphel/table"
	"aphel/tenant"
)

type book struct {
	ID        string       `db:"id,key"`
	Name      string       `db:"name,audit"`
	Author    string       `db:"author,audit"`
	Code      string       `db:"code,fixed"`
	CreatedAt clock.Moment `db:"created_at"`
	UpdatedAt clock.Moment `db:"updated_at"`
}

func books() *crud.Resource[book] {
	return &crud.Resource[book]{
		Table: table.New[book]("books"), Type: "book", Event: "library.book",
		Payload: func(row *book) any { return map[string]string{"name": row.Name} },
	}
}

func library(t *testing.T) (context.Context, *database.DB) {
	t.Helper()
	db := databasetest.Open(t)
	if err := migrate.Apply(t.Context(), db, migrate.Kernel); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(t.Context(), db, "CREATE TABLE books (id CHAR(36) PRIMARY KEY, name VARCHAR(50) NOT NULL UNIQUE, author VARCHAR(50) NOT NULL, "+
		"code VARCHAR(50) NOT NULL, created_at DATETIME(6) NOT NULL, updated_at DATETIME(6) NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	return access.With(tenant.With(t.Context(), tenant.New("t", db)), access.NewFullScope("someone", access.AdminRole)), db
}

func column[T any](t *testing.T, db *database.DB, statement string, arguments ...any) []T {
	t.Helper()
	found, err := database.All(t.Context(), db, database.Value[T], statement, arguments...)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func recorded(t *testing.T, db *database.DB, id string) (events, audits []string) {
	t.Helper()
	return column[string](t, db, "SELECT event_type FROM domain_events WHERE record_id = ? ORDER BY occurred_at, event_type", id),
		column[string](t, db, "SELECT action FROM audit_logs WHERE record_id = ? ORDER BY occurred_at, action", id)
}

func TestRowsOfAResource(t *testing.T) {
	ctx, db := library(t)
	for name, check := range map[string]func(context.Context, *testing.T, *database.DB){
		"every write leaves its event and audit":                     writesLeaveEventAndAudit,
		"steps run before the write and join the sorted changes":     stepsJoinTheChanges,
		"a failure anywhere undoes the row, its steps and its event": failuresUndoTheWrite,
	} {
		t.Run(name, func(t *testing.T) { check(ctx, t, db) })
	}
}

func writesLeaveEventAndAudit(ctx context.Context, t *testing.T, db *database.DB) {
	resource := books()
	row := &book{ID: clock.NewID(), Name: "First", Author: "Ana", Code: "one"}
	if err := resource.Create(ctx, row); err != nil {
		t.Fatal(err)
	}
	if row.CreatedAt.IsZero() || !row.CreatedAt.Equal(row.UpdatedAt.Time) {
		t.Errorf("a new row is stamped %v and %v", row.CreatedAt, row.UpdatedAt)
	}
	after := *row
	after.Name, after.Code = "Second", "two"
	if err := resource.Update(ctx, row, &after); err != nil {
		t.Fatal(err)
	}
	stored, err := resource.Table.Find(ctx, db, row.ID)
	if err != nil || stored == nil || stored.Name != "Second" || stored.Code != "one" || !stored.CreatedAt.Equal(row.CreatedAt.Time) {
		t.Errorf("stored %+v, %v", stored, err)
	}
	if err := resource.Delete(ctx, &after); err != nil {
		t.Fatal(err)
	}
	if left := column[int](t, db, "SELECT COUNT(*) FROM books WHERE id = ?", row.ID); left[0] != 0 {
		t.Error("the row is still there")
	}
	wanted := []string{"library.book.created", "library.book.updated", "library.book.deleted"}
	if events, audits := recorded(t, db, row.ID); !slices.Equal(events, wanted) || !slices.Equal(audits, wanted) {
		t.Errorf("events %v, audits %v", events, audits)
	}
}

func stepsJoinTheChanges(ctx context.Context, t *testing.T, db *database.DB) {
	resource := books()
	row := &book{ID: clock.NewID(), Name: "Stepped", Author: "Ana"}
	step := func(ctx context.Context, tx *database.Tx) ([]change.Field, error) {
		if before := column[int](t, db, "SELECT COUNT(*) FROM books WHERE id = ?", row.ID); before[0] != 0 {
			t.Error("the row was written before the step")
		}
		return []change.Field{{Field: "chapters", New: 3}}, nil
	}
	if err := resource.Create(ctx, row, step); err != nil {
		t.Fatal(err)
	}
	fields := column[string](t, db, "SELECT CAST(JSON_EXTRACT(changes, '$[*].field') AS CHAR) FROM audit_logs WHERE record_id = ?", row.ID)
	if !slices.Equal(fields, []string{`["author", "chapters", "name"]`}) {
		t.Errorf("audited %v", fields)
	}
}

func failuresUndoTheWrite(ctx context.Context, t *testing.T, db *database.DB) {
	refusal := errors.New("refused")
	note := func(ctx context.Context, tx *database.Tx) ([]change.Field, error) {
		_, err := database.Exec(ctx, tx, "INSERT INTO books VALUES ('note', 'Note', '', '', UTC_TIMESTAMP(6), UTC_TIMESTAMP(6))")
		return nil, err
	}
	refuse := func(context.Context, *database.Tx) ([]change.Field, error) { return nil, refusal }
	saving := books()
	saving.Save = func(context.Context, *database.Tx, *book) error { return refusal }
	for name, write := range map[string]func(*book) error{
		"a later step":     func(row *book) error { return books().Create(ctx, row, note, refuse) },
		"the related rows": func(row *book) error { return saving.Create(ctx, row, note) },
	} {
		row := &book{ID: clock.NewID(), Name: "First"}
		if err := write(row); !errors.Is(err, refusal) {
			t.Errorf("%s: got %v", name, err)
		}
		events, audits := recorded(t, db, row.ID)
		if left := column[int](t, db, "SELECT COUNT(*) FROM books WHERE id IN ('note', ?)", row.ID); left[0] != 0 || len(events)+len(audits) != 0 {
			t.Errorf("%s: %d rows, events %v and audits %v stayed", name, left[0], events, audits)
		}
	}
}

func TestVersionsCompareWithThePrecisionTheyWereSentWith(t *testing.T) {
	current := time.Date(2026, 5, 4, 3, 2, 1, 123_456_000, time.UTC)
	for name, sent := range map[string]struct {
		expected *time.Time
		accepted bool
	}{
		"nothing":            {nil, true},
		"seconds":            {new(current.Truncate(time.Second)), true},
		"milliseconds":       {new(current.Truncate(time.Millisecond)), true},
		"microseconds":       {new(current), true},
		"another zone":       {new(current.In(time.FixedZone("", -3*60*60))), true},
		"another second":     {new(current.Truncate(time.Second).Add(time.Second)), false},
		"other milliseconds": {new(current.Truncate(time.Millisecond).Add(time.Millisecond)), false},
		"other microseconds": {new(current.Add(time.Microsecond)), false},
	} {
		err := crud.CheckVersion(sent.expected, current)
		if accepted := err == nil; accepted != sent.accepted || !accepted && !fault.Is(err, crud.CodeVersionConflict) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

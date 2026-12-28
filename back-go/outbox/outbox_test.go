package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/database/databasetest"
	"aphel/jobs"
	"aphel/tenant"
)

const setup = "CREATE TABLE domain_events (id CHAR(36) PRIMARY KEY, event_type VARCHAR(150) NOT NULL, record_type VARCHAR(100), record_id CHAR(36), actor_type VARCHAR(20) NOT NULL, " +
	"actor_id VARCHAR(64), payload JSON NOT NULL, causation JSON, execution JSON, origin_type VARCHAR(64), origin_id VARCHAR(64), occurred_at DATETIME(6) NOT NULL, dispatched_at DATETIME(6));" +
	"CREATE TABLE jobs (id CHAR(36) PRIMARY KEY, queue VARCHAR(64) NOT NULL, kind VARCHAR(150) NOT NULL, payload JSON NOT NULL, max_attempts INT NOT NULL, run_at DATETIME(6) NOT NULL, " +
	"unique_key VARCHAR(191) UNIQUE, seq INT AUTO_INCREMENT UNIQUE);"

func open(t *testing.T) (context.Context, *database.DB) {
	t.Helper()
	db := databasetest.Open(t)
	if err := db.Session(t.Context(), func(session *database.Session) error { return session.Script(t.Context(), setup) }); err != nil {
		t.Fatal(err)
	}
	return tenant.With(t.Context(), tenant.New("t", db)), db
}

func happen(t *testing.T, db *database.DB, kind string, after time.Duration) string {
	t.Helper()
	id := clock.NewID()
	_, err := database.Exec(t.Context(), db, "INSERT INTO domain_events (id, event_type, actor_type, payload, occurred_at) VALUES (?, ?, 'user', '{\"n\": 1}', ?)",
		id, kind, clock.Now().Add(after))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func queued(t *testing.T, db *database.DB, kind string) []delivery {
	t.Helper()
	found, err := database.All(t.Context(), db, database.Value[database.Stored[delivery]], "SELECT payload FROM jobs WHERE kind = ? ORDER BY seq", kind)
	if err != nil {
		t.Fatal(err)
	}
	deliveries := make([]delivery, len(found))
	for index := range found {
		deliveries[index] = found[index].Value
	}
	return deliveries
}

func offering(consumers ...Consumer) *Outbox {
	return &Outbox{Active: func(context.Context) ([]Consumer, error) { return consumers, nil }}
}

func accepting(name, prefix string) Consumer {
	return Consumer{Name: name, Accepts: func(kind string) bool { return strings.HasPrefix(kind, prefix) }}
}

func TestEventsBecomeOneJobPerInterestedConsumer(t *testing.T) {
	ctx, db := open(t)
	later := happen(t, db, "deal.won", time.Minute)
	first := happen(t, db, "deal.created", 0)
	ignored := happen(t, db, "note.created", time.Second)
	sometimes := Consumer{Name: "sometimes", When: func(_ context.Context, kind string) bool { return kind == "deal.won" }}
	box := offering(accepting("deals", "deal."), sometimes, accepting("nothing", "x."))
	for range 2 {
		if err := box.Dispatch(ctx, jobs.Reserved{}); err != nil {
			t.Fatal(err)
		}
	}
	if found := queued(t, db, ConsumeKind); !slices.Equal(found, []delivery{{first, "deals"}, {later, "deals"}, {later, "sometimes"}}) {
		t.Errorf("queued %+v", found)
	}
	if waiting, err := database.Exists(ctx, db, "SELECT 1 FROM domain_events WHERE dispatched_at IS NULL"); err != nil || waiting {
		t.Errorf("events are still waiting, %s among them: %v", ignored, err)
	}
	if found := queued(t, db, jobs.DispatchKind); len(found) != 0 {
		t.Error("a short batch asked for another dispatch")
	}
}

func TestAFailedDispatchLeavesTheEventsForTheNext(t *testing.T) {
	ctx, db := open(t)
	first, second := happen(t, db, "deal.created", 0), happen(t, db, "deal.won", time.Second)
	broken := offering(accepting("deals", "deal."), Consumer{Name: strings.Repeat("x", 200), Accepts: func(kind string) bool { return kind == "deal.won" }})
	if err := broken.Dispatch(ctx, jobs.Reserved{}); err == nil {
		t.Fatal("a job that cannot be written was accepted")
	}
	if found := queued(t, db, ConsumeKind); len(found) != 0 {
		t.Errorf("queued %+v", found)
	}
	if err := offering(accepting("deals", "deal.")).Dispatch(ctx, jobs.Reserved{}); err != nil {
		t.Fatal(err)
	}
	if found := queued(t, db, ConsumeKind); !slices.Equal(found, []delivery{{first, "deals"}, {second, "deals"}}) {
		t.Errorf("queued %+v", found)
	}
	unavailable := &Outbox{Active: func(context.Context) ([]Consumer, error) { return nil, errors.New("no state") }}
	if err := unavailable.Dispatch(ctx, jobs.Reserved{}); err == nil {
		t.Error("events were dispatched without knowing the consumers")
	}
}

func TestLongQueuesGoInBatchesAndAskForMore(t *testing.T) {
	ctx, db := open(t)
	total := 2*batchSize + 1
	values := make([]string, total)
	for index := range values {
		values[index] = fmt.Sprintf("('%s', 'deal.created', 'user', '{}', UTC_TIMESTAMP(6))", clock.NewID())
	}
	if _, err := database.Exec(ctx, db, "INSERT INTO domain_events (id, event_type, actor_type, payload, occurred_at) VALUES "+strings.Join(values, ", ")); err != nil {
		t.Fatal(err)
	}
	if err := offering(accepting("deals", "deal.")).Dispatch(ctx, jobs.Reserved{}); err != nil {
		t.Fatal(err)
	}
	if found := queued(t, db, ConsumeKind); len(found) != total {
		t.Errorf("queued %d of %d", len(found), total)
	}
	if found := queued(t, db, jobs.DispatchKind); len(found) != 1 {
		t.Errorf("asked for %d dispatches", len(found))
	}
}

func TestEventsHeldByAnotherDispatcherAreSkipped(t *testing.T) {
	ctx, db := open(t)
	held, free := happen(t, db, "deal.created", 0), happen(t, db, "deal.won", time.Second)
	outside := ctx
	err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.All(ctx, tx, database.Value[string], "SELECT id FROM domain_events WHERE id = ? FOR UPDATE", held); err != nil {
			return err
		}
		return offering(accepting("deals", "deal.")).Dispatch(outside, jobs.Reserved{})
	})
	if err != nil {
		t.Fatal(err)
	}
	if found := queued(t, db, ConsumeKind); !slices.Equal(found, []delivery{{free, "deals"}}) {
		t.Errorf("queued %+v", found)
	}
}

func TestADeliveryReachesOnlyItsConsumer(t *testing.T) {
	ctx, db := open(t)
	known := happen(t, db, "deal.created", 0)
	refusal := errors.New("busy")
	var received []change.Event
	box := offering(
		Consumer{Name: "other", Consume: func(context.Context, change.Event) error { t.Error("another consumer was called"); return nil }},
		Consumer{Name: "deals", Consume: func(_ context.Context, event change.Event) error { received = append(received, event); return refusal }},
	)
	consume := func(event, consumer string) error {
		written, err := json.Marshal(delivery{event, consumer})
		if err != nil {
			t.Fatal(err)
		}
		return box.Consume(ctx, jobs.Reserved{Payload: written})
	}
	if err := consume(known, "deals"); !errors.Is(err, refusal) {
		t.Errorf("the failure of the consumer became %v", err)
	}
	if len(received) != 1 || received[0].ID != known || received[0].Type != "deal.created" || string(received[0].Payload) != `{"n": 1}` {
		t.Errorf("received %+v", received)
	}
	if err := consume(clock.NewID(), "deals"); err != nil || len(received) != 1 {
		t.Errorf("a lost event: %v", err)
	}
	if err := consume(known, "removed"); err == nil {
		t.Error("the delivery of an unknown consumer was dropped in silence")
	}
}

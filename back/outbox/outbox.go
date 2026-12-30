package outbox

import (
	"context"
	"log/slog"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/tenant"
)

const (
	ConsumeKind = "event.consume"
	batchSize   = 100
	budget      = 20 * time.Second
	followUpKey = jobs.DispatchKind + ":follow-up"
)

var Schedule = jobs.Schedule{Kind: jobs.DispatchKind, Cron: "*/30 * * * * *", MaxAttempts: 1}

type Consumer struct {
	Name    string
	Accepts func(eventType string) bool
	When    func(ctx context.Context, eventType string) bool
	Consume func(ctx context.Context, event change.Event) error
}

func (c *Consumer) wants(ctx context.Context, eventType string) bool {
	return c.When != nil && c.When(ctx, eventType) || c.Accepts != nil && c.Accepts(eventType)
}

type Outbox struct {
	Active func(ctx context.Context) ([]Consumer, error)
}

type delivery struct {
	EventID  string `json:"event_id"`
	Consumer string `json:"consumer"`
}

func (o *Outbox) Dispatch(ctx context.Context, _ jobs.Reserved) error {
	consumers, err := o.Active(ctx)
	if err != nil {
		return err
	}
	for started := time.Now(); time.Since(started) < budget; {
		dispatched, err := dispatchBatch(ctx, consumers)
		if err != nil || dispatched < batchSize {
			return err
		}
	}
	return nil
}

func dispatchBatch(ctx context.Context, consumers []Consumer) (dispatched int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		events, err := database.All(ctx, tx, func(row database.Row) (found [2]string, err error) {
			return found, row.Scan(&found[0], &found[1])
		}, "SELECT id, event_type FROM domain_events WHERE dispatched_at IS NULL ORDER BY occurred_at, id LIMIT ? FOR UPDATE SKIP LOCKED", batchSize)
		if err != nil || len(events) == 0 {
			return err
		}
		var ids []string
		var wanted []jobs.Job
		for _, event := range events {
			ids = append(ids, event[0])
			wanted = append(wanted, deliveries(ctx, consumers, event[0], event[1])...)
		}
		if err := jobs.EnqueueAll(ctx, tx, wanted); err != nil {
			return err
		}
		dispatched = len(events)
		if _, err := database.Run(ctx, tx, database.NewStatement("UPDATE domain_events SET dispatched_at = UTC_TIMESTAMP(6) WHERE id IN ").AddList(ids)); err != nil {
			return err
		}
		if dispatched < batchSize {
			return nil
		}
		_, err = jobs.Enqueue(ctx, tx, jobs.Job{Kind: jobs.DispatchKind, MaxAttempts: 1, UniqueKey: followUpKey})
		return err
	})
	return dispatched, err
}

func deliveries(ctx context.Context, consumers []Consumer, id, kind string) (wanted []jobs.Job) {
	for _, consumer := range consumers {
		if consumer.wants(ctx, kind) {
			wanted = append(wanted, jobs.Job{Kind: ConsumeKind, Payload: delivery{id, consumer.Name}, UniqueKey: "event:" + id + ":" + consumer.Name})
		}
	}
	return wanted
}

func (o *Outbox) Consume(ctx context.Context, job jobs.Reserved) error {
	var wanted delivery
	if err := job.Read(&wanted); err != nil {
		return err
	}
	consumers, err := o.Active(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	for _, consumer := range consumers {
		if consumer.Name != wanted.Consumer {
			continue
		}
		event, err := change.FindEvent(ctx, db, wanted.EventID)
		if err != nil {
			return err
		}
		if event == nil {
			slog.WarnContext(ctx, "the domain event no longer exists; skipping its delivery", "event", wanted.EventID, "consumer", wanted.Consumer)
			return nil
		}
		return consumer.Consume(ctx, *event)
	}
	return fault.Newf(fault.Internal, "", "no event consumer is registered with name %s", wanted.Consumer)
}

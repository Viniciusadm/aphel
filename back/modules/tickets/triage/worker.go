package triage

import (
	"context"
	"log/slog"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/aifields"
	"aphel/contracts/crm"
	"aphel/contracts/tickets"
	"aphel/jobs"
	"aphel/modules/tickets/desk"
	"aphel/outbox"
)

const (
	contactCreated = "contact.created"
	contactUpdated = "contact.updated"
	sweepJob       = "tickets.triage_sweep"
	patience       = 10 * time.Minute
)

var (
	Consumer = outbox.Consumer{Name: "tickets.triage", Consume: consume, Accepts: func(event string) bool {
		return event == aifields.Decided || event == contactCreated || event == contactUpdated
	}}
	Jobs      = map[string]jobs.Handler{sweepJob: sweep, digestJob: digest}
	Schedules = []jobs.Schedule{{Kind: sweepJob, Cron: "0 */5 * * * *", MaxAttempts: 1}}
)

func consume(ctx context.Context, event change.Event) error {
	if event.Record == nil {
		return nil
	}
	ctx = desk.AsSystem(ctx)
	switch {
	case event.Type == aifields.Decided && event.Record.Type == tickets.Inbound:
		return resolve(ctx, event.Record.ID, byAI)
	case event.Type != aifields.Decided && event.Record.Type == crm.Contact:
		return releaseFor(ctx, event.Record.ID)
	}
	return nil
}

func sweep(ctx context.Context, _ jobs.Reserved) error {
	ctx = desk.AsSystem(ctx)
	waiting, err := stale(ctx, clock.Now().Add(-patience))
	if err != nil {
		return err
	}
	for _, id := range waiting {
		if err := release(ctx, id); err != nil {
			return err
		}
		if err := resolve(ctx, id, timedOut); err != nil {
			slog.WarnContext(ctx, "received message triage could not be concluded", "error", err, "id", id)
		}
	}
	return nil
}

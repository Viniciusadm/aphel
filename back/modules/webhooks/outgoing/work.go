package outgoing

import (
	"context"
	"log/slog"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/tenant"
)

const (
	stalledMinutes = 10
	stalledAtOnce  = 500
	purgedAtOnce   = 5000
	purgeRounds    = 20
)

func Wanted(ctx context.Context, eventType string) bool {
	_, known, err := module.FindPublicEvent(ctx, eventType)
	return err == nil && known
}

func FanOut(ctx context.Context, event change.Event) error {
	ctx = access.With(ctx, access.System())
	active, err := activeEndpoints(ctx)
	if err != nil {
		return err
	}
	var interested []*Endpoint
	for index := range active {
		if active[index].wants(event.Type) {
			interested = append(interested, &active[index])
		}
	}
	if len(interested) == 0 {
		return nil
	}
	shown, err := render(ctx, &event)
	if err != nil || shown == nil {
		return err
	}
	bodies := map[string]string{}
	for _, endpoint := range interested {
		viewer := viewerOf(endpoint)
		if _, known := bodies[viewer]; known {
			continue
		}
		if bodies[viewer], err = shown.restricted(ctx, endpoint.CreatedBy); err != nil {
			return err
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, endpoint := range interested {
			added, key := newDelivery(endpoint, event.ID, event.Type, byEvent, bodies[viewerOf(endpoint)]), "event:"+event.ID+":"+endpoint.ID
			added.DedupeKey = &key
			if err := added.enqueue(ctx, tx); err != nil {
				return err
			}
		}
		return nil
	})
}

func viewerOf(endpoint *Endpoint) string {
	if endpoint.CreatedBy == nil {
		return ""
	}
	return *endpoint.CreatedBy
}

func Deliver(ctx context.Context, reserved jobs.Reserved) error {
	var job deliverJob
	if err := reserved.Read(&job); err != nil {
		return err
	}
	deliveryID, valid := clock.ParseID(job.DeliveryID)
	if !valid {
		return fault.New(fault.Internal, "", "webhook delivery job without a valid delivery_id")
	}
	endpointID, valid := clock.ParseID(job.EndpointID)
	if !valid {
		return fault.New(fault.Internal, "", "webhook delivery job without a valid endpoint_id")
	}
	ctx = access.With(ctx, access.System())
	waiting, err := findDelivery(ctx, endpointID, deliveryID)
	if err != nil || waiting == nil || waiting.Status != pending {
		return err
	}
	endpoint, err := findEndpoint(ctx, endpointID)
	if err != nil || endpoint == nil {
		return err
	}
	return deliver(ctx, endpoint, waiting, 0)
}

func Maintain(ctx context.Context, _ jobs.Reserved) error {
	settings, err := currentSettings(ctx)
	if err != nil {
		return err
	}
	at := clock.Now()
	stalled, err := stalledDeliveries(ctx, at)
	if err != nil {
		return err
	}
	requeued := 0
	for index := range stalled {
		added, err := jobs.EnqueueNow(ctx, stalled[index].queued(at))
		if err != nil {
			return err
		}
		if added {
			requeued++
		}
	}
	before, purged := at.AddDate(0, 0, -int(settings.RetentionDays)), int64(0)
	for range purgeRounds {
		removed, err := purgeDeliveries(ctx, before)
		if err != nil {
			return err
		}
		if purged += removed; removed < purgedAtOnce {
			break
		}
	}
	if requeued > 0 || purged > 0 {
		slog.InfoContext(ctx, "webhooks maintenance finished", "requeued", requeued, "purged", purged)
	}
	return nil
}

package outgoing

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/webhooks"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/organization"
	"aphel/outbound"
	"aphel/payload"
	"aphel/secrets"
	"aphel/tenant"
)

type status string

const (
	pending   status = "pending"
	succeeded status = "succeeded"
	failed    status = "failed"

	byEvent      = "event"
	byTest       = "test"
	byRedelivery = "redelivery"

	DeliverKind   = "webhook.deliver"
	EventDisabled = "webhook_endpoint.disabled"
	testEvent     = "webhook.test"

	eventAttempts  = 7
	manualAttempts = 1
	jobAttempts    = 3
	longestError   = 500
	inlineTime     = 10 * time.Second
)

var retryDelays = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour}

type Delivery struct {
	ID             string  `db:"id,key" json:"id"`
	EndpointID     string  `db:"endpoint_id" json:"endpoint_id"`
	EventID        string  `db:"event_id" json:"event_id"`
	EventType      string  `db:"event_type" json:"event_type"`
	Trigger        string  `db:"trigger_kind" json:"trigger"`
	DedupeKey      *string `db:"dedupe_key" json:"-"`
	RedeliveryOf   *string `db:"redelivery_of" json:"redelivery_of"`
	Body           string  `db:"body" json:"-"`
	Status         status  `db:"status" json:"status"`
	Attempts       int     `db:"attempts" json:"attempts"`
	MaxAttempts    int     `db:"max_attempts" json:"max_attempts"`
	NextAttemptAt  *moment `db:"next_attempt_at" json:"next_attempt_at"`
	LastAttemptAt  *moment `db:"last_attempt_at" json:"last_attempt_at"`
	ResponseStatus *int    `db:"response_status" json:"response_status"`
	ResponseBody   *string `db:"response_body" json:"response_body"`
	Duration       *int64  `db:"duration_ms" json:"duration_ms"`
	Error          *string `db:"error" json:"error"`
	RequestedBy    *string `db:"requested_by" json:"requested_by"`
	CreatedAt      moment  `db:"created_at" json:"created_at"`
	CompletedAt    *moment `db:"completed_at" json:"completed_at"`
}

type detailed struct {
	*Delivery
	Sent any `json:"request_body"`
}

type deliverJob struct {
	DeliveryID string `json:"delivery_id"`
	EndpointID string `json:"endpoint_id"`
}

func newDelivery(endpoint *Endpoint, event, kind, trigger, body string) *Delivery {
	at := now()
	added := &Delivery{
		ID: clock.NewID(), EndpointID: endpoint.ID, EventID: event, EventType: kind, Trigger: trigger, Body: body,
		Status: pending, MaxAttempts: manualAttempts, NextAttemptAt: &at, CreatedAt: at,
	}
	if trigger == byEvent {
		added.MaxAttempts = eventAttempts
	}
	return added
}

func (d *Delivery) queued(at time.Time) jobs.Job {
	return jobs.Job{
		Kind: DeliverKind, Payload: deliverJob{d.ID, d.EndpointID}, RunAt: &at, MaxAttempts: jobAttempts,
		UniqueKey: "webhook_delivery:" + d.ID + ":" + strconv.Itoa(d.Attempts),
	}
}

func missingDelivery() error {
	return fault.New(fault.NotFound, codeDeliveryNotFound, "webhook delivery was not found")
}

func (e *Endpoint) delivery(ctx context.Context, written string) (*Delivery, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missingDelivery()
	}
	found, err := findDelivery(ctx, e.ID, id)
	if err == nil && found == nil {
		err = missingDelivery()
	}
	return found, err
}

func deliveriesOf(ctx context.Context, id, wanted string, page httpapi.Page) ([]Delivery, int, error) {
	switch status(wanted) {
	case "", pending, succeeded, failed:
	default:
		return nil, 0, fault.Field("invalid query", "status", "must be pending, succeeded or failed")
	}
	endpoint, err := load(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	return findDeliveries(ctx, endpoint.ID, wanted, page)
}

func detailsOf(ctx context.Context, endpointID, id string) (*detailed, error) {
	endpoint, err := load(ctx, endpointID)
	if err != nil {
		return nil, err
	}
	found, err := endpoint.delivery(ctx, id)
	if err != nil {
		return nil, err
	}
	var sent any
	if payload.Decode([]byte(found.Body), &sent) != nil {
		sent = found.Body
	}
	return &detailed{found, sent}, nil
}

func sendTest(ctx context.Context, id string) (*Delivery, error) {
	endpoint, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	organization, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	author, event := change.ActorOf(scope), clock.NewID()
	body, err := payload.Encode(map[string]any{
		"id": event, "type": testEvent, "actor": map[string]any{"type": author.Kind, "id": author.ID}, "occurred_at": clock.Millis(clock.Now()),
		"data": map[string]any{"endpoint_id": endpoint.ID, "message": "Evento de teste enviado pelo " + organization.ProductName() + "."},
	})
	if err != nil {
		return nil, err
	}
	added := newDelivery(endpoint, event, testEvent, byTest, string(body))
	added.RequestedBy = &scope.UserID
	changes := []change.Field{{Field: "delivery_id", New: added.ID}}
	err = endpoint.save(ctx, "tested", changes, func(ctx context.Context, tx *database.Tx) error {
		_, err := added.insert(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return added, deliver(access.With(ctx, access.System()), endpoint, added, inlineTime)
}

func redeliver(ctx context.Context, endpointID, id string) (*Delivery, error) {
	endpoint, err := load(ctx, endpointID)
	if err != nil {
		return nil, err
	}
	original, err := endpoint.delivery(ctx, id)
	if err != nil {
		return nil, err
	}
	if !endpoint.Active {
		return nil, fault.New(fault.Conflict, codeDisabled, "the webhook endpoint is disabled; enable it before resending")
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	added := newDelivery(endpoint, original.EventID, original.EventType, byRedelivery, original.Body)
	added.RequestedBy, added.RedeliveryOf = &scope.UserID, &original.ID
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return added, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := added.enqueue(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: deliveryType, ID: added.ID}, Type: "webhook_delivery.redelivered",
			Payload: map[string]any{"endpoint_id": endpoint.ID, "event_id": original.EventID, "event_type": original.EventType, "redelivery_of": original.ID},
			Changes: []change.Field{{Field: "redelivery_of", New: original.ID}},
		})
	})
}

func (d *Delivery) enqueue(ctx context.Context, tx *database.Tx) error {
	added, err := d.insert(ctx, tx)
	if err == nil && added {
		_, err = jobs.Enqueue(ctx, tx, d.queued(d.CreatedAt.Time))
	}
	return err
}

func deliver(ctx context.Context, endpoint *Endpoint, delivery *Delivery, most time.Duration) error {
	if !endpoint.Active {
		return delivery.cancel(ctx, "the endpoint is disabled")
	}
	policy, err := outbound.Current(ctx)
	if err != nil {
		return err
	}
	if most > 0 {
		policy.Timeout = min(policy.Timeout, most)
	}
	return delivery.finish(ctx, endpoint, delivery.send(ctx, policy, endpoint))
}

func (d *Delivery) send(ctx context.Context, policy outbound.Policy, endpoint *Endpoint) *outbound.Reply {
	secret, err := secrets.Reveal(ctx, endpoint.secretKey())
	if err != nil || secret == nil {
		problem := "the endpoint has no signing secret"
		if err != nil {
			slog.WarnContext(ctx, "webhook signing secret unavailable", "endpoint_id", endpoint.ID, "error", err)
			problem = "the signing secret is unavailable"
		}
		return &outbound.Reply{Error: &problem}
	}
	return policy.Send(ctx, outbound.Request{URL: endpoint.URL, Method: http.MethodPost, Body: d.Body, Headers: webhooks.Headers(d.ID, d.EventType, *secret, d.Body)})
}

func retryAfter(attempts int) time.Duration {
	return retryDelays[min(max(attempts-1, 0), len(retryDelays)-1)]
}

func (d *Delivery) finish(ctx context.Context, endpoint *Endpoint, reply *outbound.Reply) error {
	settings, err := currentSettings(ctx)
	if err != nil {
		return err
	}
	at, duration := now(), reply.Duration.Milliseconds()
	d.Attempts++
	d.LastAttemptAt, d.NextAttemptAt, d.CompletedAt = &at, nil, &at
	d.ResponseStatus, d.ResponseBody, d.Duration, d.Error = reply.Status, reply.Body, &duration, reply.Error
	if d.Error != nil && len(*d.Error) > longestError {
		cut := strings.ToValidUTF8((*d.Error)[:longestError], "")
		d.Error = &cut
	}
	retry := false
	switch {
	case reply.Succeeded():
		d.Status = succeeded
	case d.Attempts < d.MaxAttempts:
		retry = true
		next := moment{clock.Moment{Time: at.Add(retryAfter(d.Attempts))}}
		d.Status, d.NextAttemptAt, d.CompletedAt = pending, &next, nil
	default:
		d.Status = failed
	}
	counts := d.Status == failed && d.Trigger == byEvent
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := d.record(ctx, tx); err != nil {
			return err
		}
		if d.Status == succeeded {
			return endpoint.worked(ctx, tx, at)
		}
		total, err := endpoint.failed(ctx, tx, at, counts)
		if err != nil {
			return err
		}
		if retry {
			_, err := jobs.Enqueue(ctx, tx, d.queued(d.NextAttemptAt.Time))
			return err
		}
		if !counts || total < int(settings.DisableAfterFailures) {
			return nil
		}
		return endpoint.disable(ctx, tx, at, total)
	})
}

func (e *Endpoint) disable(ctx context.Context, tx *database.Tx, at moment, total int) error {
	stopped, err := e.stop(ctx, tx, at)
	if err != nil || !stopped {
		return err
	}
	recipients, err := settingsManagers(ctx, tx)
	if err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: e.ref(), Type: EventDisabled,
		Payload: map[string]any{
			"endpoint_id": e.ID, "url": e.URL, "consecutive_failures": total, "reason": failures, "recipients": append([]string{}, recipients...),
		},
		Changes: []change.Field{{Field: "is_active", Old: true, New: false}, {Field: "disabled_reason", New: failures}},
	})
}

func (d *Delivery) cancel(ctx context.Context, problem string) error {
	at := now()
	if d.LastAttemptAt == nil {
		d.LastAttemptAt = &at
	}
	d.Status, d.NextAttemptAt, d.CompletedAt, d.Error = failed, nil, d.LastAttemptAt, &problem
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return d.record(ctx, db)
}

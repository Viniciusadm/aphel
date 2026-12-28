package incoming

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"aphel/access"
	"aphel/auth"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/webhooks"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/payload"
	"aphel/secrets"
	"aphel/tenant"
	"aphel/text"
)

type status string

const (
	succeeded status = "succeeded"
	partial   status = "partial"
	failed    status = "failed"
	rejected  status = "rejected"
	skipped   status = "skipped"

	EventProcessed = "incoming_webhook.processed"

	internalCode    = "internal_error"
	internalMessage = "internal server error"

	largestEvent    = 16 * 1024
	longestDelivery = 200
	longestType     = 255
	longestMessage  = 1000
	replayKept      = 24 * time.Hour
	requestDaysKept = 30
)

func (status) Choices() []string {
	return []string{string(succeeded), string(partial), string(failed), string(rejected)}
}

var tokenShape = regexp.MustCompile(`^` + tokenPrefix + `[0-9a-fA-F]{32,}$`)

type delivery struct {
	contentType *string
	signature   string
	id          string
	headers     map[string]string
	body        []byte
	readable    bool
	size        int64
	ip          *string
}

type refusal struct {
	status  int
	code    string
	message string
	fields  []fault.Violation
}

type reception struct {
	webhook  *Webhook
	log      *detailed
	started  time.Time
	delivery *delivery
	replay   string
}

func received(webhook *Webhook, sent *delivery) *reception {
	now := clock.Now()
	entry := &detailed{Headers: sent.headers, request: request{
		ID: clock.NewID(), WebhookID: webhook.ID, ReceivedAt: clock.Moment{Time: now}, IP: sent.ip, Size: sent.size, Truncated: true,
		Answered: http.StatusOK, Results: []outcome{},
	}}
	if sent.contentType != nil {
		kind := text.Cut(*sent.contentType, longestType)
		entry.ContentType = &kind
	}
	if sent.readable {
		logged, truncated := bodyToLog(sent.body)
		entry.Body, entry.Truncated = &logged, truncated
	}
	return &reception{webhook: webhook, log: entry, started: time.Now(), delivery: sent}
}

func receive(ctx context.Context, token string, sent *delivery) (*request, *refusal, error) {
	token = strings.TrimSpace(token)
	if !tokenShape.MatchString(token) {
		return nil, nil, missing()
	}
	webhook, err := findByToken(ctx, auth.TokenDigest(token))
	if err != nil {
		return nil, nil, err
	}
	if webhook == nil {
		return nil, nil, missing()
	}
	r := received(webhook, sent)
	if err := webhook.touch(ctx, r.log.ReceivedAt.Time); err != nil {
		return nil, nil, err
	}
	refused, err := r.process(ctx)
	if err != nil {
		return nil, nil, err
	}
	r.log.Duration = time.Since(r.started).Milliseconds()
	if refused != nil {
		message := text.Cut(refused.message, longestMessage)
		r.log.Answered, r.log.Code, r.log.Message = refused.status, &refused.code, &message
	}
	return &r.log.request, refused, r.log.insert(ctx)
}

func (r *reception) process(ctx context.Context) (*refusal, error) {
	r.log.Status = rejected
	switch {
	case !r.delivery.readable:
		return &refusal{status: http.StatusRequestEntityTooLarge, code: "webhook_payload_too_large", message: "the request body is too large"}, nil
	case !r.webhook.Active:
		return &refusal{status: http.StatusForbidden, code: "incoming_webhook_disabled", message: "this incoming webhook is disabled"}, nil
	}
	if id := strings.TrimSpace(r.delivery.id); id != "" {
		r.replay = auth.TokenDigest("delivery:" + text.Cut(id, longestDelivery))
	}
	if r.webhook.Signed {
		if refused := r.authenticate(ctx); refused != nil {
			return refused, nil
		}
	}
	kind := ""
	if r.delivery.contentType != nil {
		kind = *r.delivery.contentType
	}
	content, err := parseBody(kind, r.delivery.body)
	if err != nil {
		return &refusal{status: http.StatusUnprocessableEntity, code: "invalid_webhook_payload", message: err.Error()}, nil
	}
	if r.replay != "" {
		isNew, err := r.webhook.remember(ctx, r.replay, r.log.ReceivedAt.Time)
		if err != nil {
			return nil, err
		}
		if !isNew {
			return &refusal{status: http.StatusConflict, code: "webhook_replayed", message: "this delivery was already received"}, nil
		}
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	owner, err := app.LoadScope(ctx, r.webhook.CreatedBy)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		r.log.Status = failed
		refused := &refusal{status: http.StatusForbidden, code: "incoming_webhook_owner_unavailable", message: "the user who created this webhook is no longer active in the organization"}
		return refused, r.webhook.forget(ctx, r.replay)
	}
	return r.execute(access.With(ctx, owner), content)
}

func (r *reception) authenticate(ctx context.Context) *refusal {
	secret, err := secrets.Reveal(ctx, r.webhook.secretKey())
	if err != nil {
		slog.ErrorContext(ctx, "incoming webhook secret unavailable", "error", err, "webhook_id", r.webhook.ID)
		r.log.Status = failed
		return &refusal{status: http.StatusInternalServerError, code: internalCode, message: internalMessage}
	}
	problem := signatureMismatch
	var verified *signature
	if secret != nil {
		verified, problem = verify(*secret, r.delivery.signature, r.delivery.body, r.log.ReceivedAt.Time, r.webhook.Tolerance)
	}
	if problem != "" {
		return &refusal{status: http.StatusUnauthorized, code: "invalid_webhook_signature", message: problem}
	}
	if r.replay == "" {
		r.replay = auth.TokenDigest(verified.key())
	}
	return nil
}

func (r *reception) execute(ctx context.Context, content any) (refused *refusal, err error) {
	running := &execution{content: content, records: []any{}}
	r.log.Status = succeeded
	for index := range r.webhook.Actions {
		action := &r.webhook.Actions[index]
		done := outcome{Index: index, Type: action.Type, Status: skipped}
		if refused == nil {
			refused = running.attempt(ctx, action, &done)
		}
		r.log.Results = append(r.log.Results, done)
	}
	if err := r.publish(ctx, content); err != nil {
		return nil, err
	}
	if refused == nil {
		return nil, nil
	}
	if r.log.Status = partial; len(running.records) == 0 {
		r.log.Status = failed
		err = r.webhook.forget(ctx, r.replay)
	}
	return refused, err
}

func (r *reception) publish(ctx context.Context, content any) error {
	written, err := payload.Encode(content)
	if err != nil {
		return err
	}
	if len(written) > largestEvent {
		content = nil
	}
	var events []change.Mutation
	for _, done := range r.log.Results {
		if done.Status == succeeded {
			events = append(events, change.Mutation{
				Record: &change.Ref{Type: *done.RecordType, ID: *done.RecordID}, Type: EventProcessed,
				Payload: map[string]any{"incoming_webhook_id": r.webhook.ID, "request_id": r.log.ID, "operation": done.Operation, "body": content},
			})
		}
	}
	if len(events) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for _, event := range events {
			if err := change.Publish(ctx, tx, event); err != nil {
				return err
			}
		}
		return nil
	})
}

func refusalOf(index int, action *webhooks.WebhookAction, problem *problem) *refusal {
	switch problem.kind {
	case denied:
		return &refusal{
			status: http.StatusForbidden, code: "incoming_webhook_permission_denied",
			message: fmt.Sprintf("the user who created this webhook cannot run action %d (%s)", index, action.Type),
		}
	case broken:
		return &refusal{status: http.StatusInternalServerError, code: internalCode, message: internalMessage}
	}
	refused := &refusal{
		status: http.StatusUnprocessableEntity, code: "webhook_mapping_failed",
		message: fmt.Sprintf("action %d (%s) failed: %s", index, action.Type, problem.Message),
	}
	for _, field := range problem.Fields {
		refused.fields = append(refused.fields, fault.Violation{Field: fmt.Sprintf("actions.%d.%s", index, field.Field), Message: field.Message})
	}
	return refused
}

func Purge(ctx context.Context, _ jobs.Reserved) error { return purgeOld(ctx, clock.Now()) }

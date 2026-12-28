package guest

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/limit"
	"aphel/mail"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/store"
	"aphel/payload"
	"aphel/records"
	"aphel/tenant"
)

const (
	EventJob = "plugin.event"

	httpEffectTime = 30 * time.Second
	longestChain   = 16
	outcomeUnknown = "plugin_http_outcome_unknown"
)

var emailLimit = limit.Limiter{Scope: "wasm_runtime.email", Limit: 120, Window: time.Minute}

var letterHTML = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\n", "<br>")

type StoredEvent struct {
	ID         string               `json:"id"`
	Type       string               `json:"event_type"`
	ActorType  string               `json:"actor_type"`
	ActorID    *string              `json:"actor_id"`
	RecordType *string              `json:"record_type"`
	RecordID   *string              `json:"record_id"`
	OccurredAt string               `json:"occurred_at"`
	Payload    json.RawMessage      `json:"payload"`
	Authority  *authority.Authority `json:"authority,omitempty"`
}

func Disabled() error {
	return fault.New(fault.Unavailable, catalog.CodeDisabled, "the plugin is disabled or uninstalled")
}

func RunEffect(ctx context.Context, id string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	known, err := store.FindEffect(ctx, db, id)
	if err != nil || known.Status == store.Completed {
		return err
	}
	if applied, err := db.Applied(ctx, id); err != nil {
		return err
	} else if applied {
		return store.CompleteEffect(ctx, db, id, nil)
	}
	plugin, err := catalog.Enabled(ctx, known.Plugin)
	if err != nil {
		return err
	}
	if plugin == nil {
		return Disabled()
	}
	failure := execute(ctx, db, plugin, known)
	if applied, err := db.Applied(ctx, id); err != nil {
		return err
	} else if applied {
		return store.CompleteEffect(ctx, db, id, nil)
	}
	if failure == nil {
		failure = fault.New(fault.Internal, "", "durable command did not commit a receipt")
	}
	if err := store.FailEffect(ctx, db, id, fault.From(failure).Public()); err != nil {
		return err
	}
	return failure
}

func execute(ctx context.Context, db *database.DB, plugin *catalog.Plugin, known *effect) error {
	wanted, err := readCommand(known.Command)
	if err != nil {
		return err
	}
	if err := wanted.check(ctx, plugin); err != nil {
		return err
	}
	if known.Authority == nil || known.Execution == nil {
		return fault.New(fault.Internal, "", "the stored effect has no authority or execution")
	}
	scope, err := Delegated(ctx, plugin, known.Authority)
	if err != nil {
		return err
	}
	ctx = access.With(known.Execution.Within(ctx), scope)
	once := database.Once(ctx, known.ID)
	if invoked, isInvocation := wanted.(*invocation); !isInvocation || plugin.Manifest.ProvidedOperation(invoked.Operation) == nil {
		ctx = once
	}
	if err := wanted.run(ctx, plugin, known.ID); err != nil {
		return err
	}
	return db.Finish(once)
}

func text(value any) (string, error) {
	written, err := payload.Encode(value)
	return string(written), err
}

func (c *create) run(ctx context.Context, _ *catalog.Plugin, _ string) error {
	values, err := text(c.Values)
	if err == nil {
		_, err = createRecord(ctx, c.RecordType, values)
	}
	return err
}

func (u *update) run(ctx context.Context, _ *catalog.Plugin, _ string) error {
	values, err := text(u.Values)
	if err == nil {
		_, _, err = updateRecord(ctx, u.RecordType, u.ID, values, nil)
	}
	return err
}

func (r *removal) run(ctx context.Context, _ *catalog.Plugin, _ string) error {
	if r.Kind == "delete" {
		return deleteRecord(ctx, r.RecordType, r.ID)
	}
	entity, err := entityOf(ctx, r.RecordType)
	if err != nil {
		return err
	}
	id, valid := clock.ParseID(r.ID)
	if !valid {
		return invalid("invalid record id")
	}
	return records.SetArchived(ctx, entity, id, r.Kind == "archive")
}

func inTransaction(ctx context.Context, work func(ctx context.Context, tx *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func (k *keep) run(ctx context.Context, plugin *catalog.Plugin, _ string) error {
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return store.Set(ctx, tx, plugin.Key, k.Collection, k.ID, k.Value)
	})
}

func (f *forget) run(ctx context.Context, plugin *catalog.Plugin, _ string) error {
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return store.Remove(ctx, tx, plugin.Key, f.Collection, f.ID)
	})
}

func (e *emission) run(ctx context.Context, plugin *catalog.Plugin, _ string) error {
	content, err := text(e.Payload)
	if err != nil {
		return err
	}
	return emit(ctx, plugin, e.Name, e.RecordType, e.RecordID, content)
}

func (n *notice) run(ctx context.Context, plugin *catalog.Plugin, _ string) error {
	data, err := text(n.Data)
	if err != nil {
		return err
	}
	return notify(ctx, plugin, &Notification{
		Kind: n.Name, Recipient: n.Recipient, Title: n.Title, Body: n.Body, RecordType: n.RecordType, RecordID: n.RecordID,
		Link: n.Link, Data: data, DedupeKey: n.DedupeKey,
	})
}

func (l *letter) run(ctx context.Context, plugin *catalog.Plugin, id string) error {
	if err := access.Require(ctx, sendsEmail); err != nil {
		return err
	}
	if refusal := mail.CheckRecipient(ctx, l.To, l.Purpose); refusal != nil {
		db, err := tenant.DB(ctx)
		if err != nil {
			return err
		}
		return store.FailEffect(ctx, db, id, fault.From(refusal).Public())
	}
	if err := emailLimit.Check(ctx, plugin.Key, "the plugin is sending too many e-mails; retrying later"); err != nil {
		return err
	}
	html := "<p>" + letterHTML.Replace(l.Text) + "</p>"
	if l.HTML != nil {
		html = *l.HTML
	}
	return mail.Send(ctx, mail.Message{To: l.To, Subject: l.Subject, HTML: html, Text: l.Text})
}

func (i *invocation) run(ctx context.Context, plugin *catalog.Plugin, _ string) error {
	input, err := text(i.Input)
	if err != nil {
		return err
	}
	found, err := operation(ctx, i.Operation)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, usualTime)
	defer cancel()
	if parent := change.From(ctx).Execution; parent != nil && plugin.Manifest.ProvidedOperation(i.Operation) != nil {
		execution, err := parent.Continue(plugin.Key + ":deferred")
		if err != nil {
			return err
		}
		ctx = execution.Within(ctx)
	}
	_, err = invoke(ctx, plugin, found, i.Operation, input, false)
	return err
}

type exchanged struct {
	Outcome string  `json:"outcome"`
	Status  *int    `json:"status"`
	Headers []Pair  `json:"headers"`
	Body    []int   `json:"body"`
	Error   *string `json:"error,omitempty"`
}

func outcomeOf(response *HTTPResponse) *exchanged {
	if response == nil {
		problem := outcomeUnknown
		return &exchanged{Outcome: "unknown", Headers: []Pair{}, Body: []int{}, Error: &problem}
	}
	body := make([]int, len(response.Body))
	for index, octet := range response.Body {
		body[index] = int(octet)
	}
	return &exchanged{Outcome: "response", Status: &response.Status, Headers: filled(response.Headers), Body: body}
}

func (e *exchange) run(ctx context.Context, plugin *catalog.Plugin, id string) error {
	parent := change.From(ctx).Execution
	if e.OnResponse != nil && len(parent.Chain) >= longestChain {
		return invalid("HTTP continuation chain exceeds 16 entries")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	claimed, err := store.ClaimSending(ctx, db, id)
	if err != nil {
		return err
	}
	var response *HTTPResponse
	if claimed {
		response = e.send(ctx, plugin, id)
	}
	outcome := outcomeOf(response)
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := store.CompleteEffect(ctx, tx, id, outcome); err != nil || e.OnResponse == nil {
			return err
		}
		execution, err := parent.Continue(plugin.Key)
		if err != nil {
			slog.WarnContext(ctx, "HTTP response not delivered", "plugin", plugin.Key, "effect_id", id, "error", err)
			return nil
		}
		return e.answer(ctx, tx, plugin.Key, id, execution, outcome)
	})
}

func (e *exchange) send(ctx context.Context, plugin *catalog.Plugin, id string) *HTTPResponse {
	ctx, cancel := context.WithTimeout(ctx, httpEffectTime)
	defer cancel()
	headers := slices.DeleteFunc(slices.Clone(e.Headers), func(header Pair) bool { return strings.EqualFold(header[0], idempotencyHeader) })
	request := &HTTPRequest{
		ClientIdentity: e.ClientIdentity, Authentication: e.Authentication, Method: e.Method, URL: e.URL, Headers: append(headers, Pair{"Idempotency-Key", id}),
	}
	if e.Body != nil {
		request.Body = []byte(*e.Body)
	}
	response, err := fetch(ctx, plugin, false, request)
	if err != nil {
		slog.WarnContext(ctx, "a deferred HTTP request has an unknown outcome", "plugin", plugin.Key, "effect_id", id, "code", fault.From(err).CodeName())
		return nil
	}
	return response
}

func (e *exchange) answer(ctx context.Context, tx *database.Tx, plugin, id string, execution *change.Execution, outcome *exchanged) error {
	captured, err := authority.Capture(ctx)
	if err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	content, err := payload.Encode(map[string]any{"effect_id": id, "context": e.Context, "response": outcome})
	if err != nil {
		return err
	}
	actor := change.ActorOf(scope)
	input, err := payload.Encode(StoredEvent{
		ID: id, Type: *e.OnResponse, ActorType: actor.Kind, ActorID: actor.ID, OccurredAt: clock.Offset(time.Now()), Payload: content, Authority: captured,
	})
	if err != nil {
		return err
	}
	_, err = store.RecordExecution(ctx, tx, &store.Execution{ID: execution.ID, Plugin: plugin, Source: "http:" + id, Input: input, Execution: execution})
	if err != nil {
		return err
	}
	_, err = jobs.Enqueue(ctx, tx, jobs.Job{Kind: EventJob, Payload: map[string]string{"id": execution.ID}, UniqueKey: "plugin.http.response:" + id})
	return err
}

package agents

import (
	"context"
	"slices"
	"time"

	"aphel/change"
	contract "aphel/contracts/agents"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/payload"
	"aphel/tenant"
)

const (
	documentCreated     = "document.created"
	resumeDelay         = time.Minute
	mostRunsWithReplies = 10
)

var resumed = []string{contract.StartRequested, contract.ResumeRequested, messaging.EventReceived, messaging.EventSent}

func resumes(kind string) bool { return slices.Contains(resumed, kind) }

func consumeDocument(ctx context.Context, event change.Event) error {
	var told map[string]any
	if err := payload.DecodeValues(event.Payload, &told, "document event"); err != nil {
		return err
	}
	kind, hasKind := told["record_type"].(string)
	id, hasID := told["record_id"].(string)
	document, typed := told["document_type"].(string)
	if !hasKind || !hasID || !typed {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		waits, err := waitsFor(ctx, tx, &awaitedDocument{kind, id, document})
		if err != nil {
			return err
		}
		for _, waited := range waits {
			if err := waited.followUp(documentArrived, told).enqueue(ctx, tx, 0); err != nil {
				return err
			}
		}
		return nil
	})
}

func ignored(kind string, told map[string]any) bool {
	switch kind {
	case messaging.EventSent:
		return told["sent_by_user_id"] == nil
	case messaging.EventReceived:
		return told[messaging.HandlerKey] != nil || told["automatic"] == true
	}
	return false
}

func consumeResume(ctx context.Context, event change.Event) error {
	var told map[string]any
	if err := payload.DecodeValues(event.Payload, &told, "event"); err != nil {
		return err
	}
	if event.Record == nil || ignored(event.Type, told) {
		return nil
	}
	subject := *event.Record
	if event.Type == contract.StartRequested {
		return start(ctx, subject)
	}
	ran := 0
	if event.Type != messaging.EventSent {
		var err error
		if ran, err = ranAlone(ctx, subject); err != nil {
			return err
		}
	}
	if event.Type == contract.ResumeRequested && ran == 0 {
		return start(ctx, subject)
	}
	last, err := lastRun(ctx, subject)
	if err != nil || last == nil || last.Mode != string(contract.Autonomous) {
		return err
	}
	return last.continueAfter(ctx, event.Type, ran)
}

func (r *run) continueAfter(ctx context.Context, kind string, ran int) error {
	next := &followUpPayload{Type: r.Type, Record: r.Record, Agent: r.Agent, Event: taught}
	if kind == messaging.EventReceived {
		next.Event = replied
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if kind != contract.ResumeRequested {
			waiting, err := takeReplyWait(ctx, tx, r.ID)
			if err != nil || !waiting || kind == messaging.EventSent || ran >= mostRunsWithReplies {
				return err
			}
		}
		return next.enqueue(ctx, tx, resumeDelay)
	})
}

package notifications

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/notifications"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/mail"
	"aphel/tenant"
)

const (
	eventCreated = "notification.created"

	emailJob   = "notification.email"
	pushJob    = "notification.push"
	messageJob = "notification.message"

	messageAttempts = 3
)

type delivery struct{}

func (delivery) Directory(context.Context) (notifications.Directory, error) { return directory{}, nil }

type created struct {
	Audience string `json:"audience_user_id"`
	ID       string `json:"notification_id"`
	Kind     string `json:"kind"`
}

type jobPayload struct {
	ID string `json:"notification_id"`
}

type fresh struct {
	notifications.Intent
	id     string
	inApp  bool
	moment time.Time
}

func (delivery) Dispatch(ctx context.Context, intent notifications.Intent) (notifications.Outcome, error) {
	skipped := notifications.Outcome{Result: notifications.Skipped}
	if intent.ActorID != nil && *intent.ActorID == intent.Recipient {
		return skipped, nil
	}
	recipient, err := findRecipient(ctx, intent.Recipient)
	if err != nil || recipient == nil {
		return skipped, err
	}
	definition, err := notifications.FindKind(ctx, intent.Kind)
	if err != nil {
		return skipped, err
	}
	if definition == nil {
		return notifications.Outcome{Result: notifications.Muted}, nil
	}
	stored, err := findChoices(ctx, intent.Recipient)
	if err != nil {
		return skipped, err
	}
	enabled := map[notifications.Channel]bool{}
	for _, channel := range notifications.Channels {
		if stored.enabled(definition, channel) {
			enabled[channel] = true
		}
	}
	if len(enabled) == 0 {
		return notifications.Outcome{Result: notifications.Muted}, nil
	}
	if err := localize(ctx, &intent, mail.LocaleOf(recipient.Locale)); err != nil {
		return skipped, err
	}
	if intent.Link == nil {
		if intent.Link, err = notifications.RecordPath(ctx, intent.Record); err != nil {
			return skipped, err
		}
	}
	return deliver(access.With(ctx, access.System()), intent, enabled)
}

func localize(ctx context.Context, intent *notifications.Intent, locale mail.Locale) error {
	if intent.Localized == nil {
		return nil
	}
	title, body, err := render(ctx, intent.Localized, locale)
	intent.Title = title
	if body != nil {
		intent.Body = body
	}
	return err
}

func deliver(ctx context.Context, intent notifications.Intent, enabled map[notifications.Channel]bool) (notifications.Outcome, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return notifications.Outcome{}, err
	}
	outcome := notifications.Outcome{
		Result: notifications.Delivered, ID: clock.NewID(),
		InApp: enabled[notifications.InApp], Email: enabled[notifications.Email], Push: enabled[notifications.Push],
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := insert(ctx, tx, fresh{intent, outcome.ID, outcome.InApp, clock.Now()}); err != nil {
			return err
		}
		err := change.Publish(ctx, tx, change.Mutation{Type: eventCreated, Payload: created{intent.Recipient, outcome.ID, intent.Kind}})
		if err != nil {
			return err
		}
		for _, carried := range []struct {
			channel  notifications.Channel
			kind     string
			attempts int
		}{{notifications.Email, emailJob, 0}, {notifications.Push, pushJob, 0}, {notifications.Message, messageJob, messageAttempts}} {
			if !enabled[carried.channel] {
				continue
			}
			job := jobs.Job{Kind: carried.kind, Payload: jobPayload{outcome.ID}, UniqueKey: carried.kind + ":" + outcome.ID, MaxAttempts: carried.attempts}
			if _, err := jobs.Enqueue(ctx, tx, job); err != nil {
				return err
			}
		}
		return nil
	})
	if database.Duplicated(err) {
		return notifications.Outcome{Result: notifications.Duplicate}, nil
	}
	return outcome, err
}

func jobNotification(ctx context.Context, job jobs.Reserved) (*kept, error) {
	var payload jobPayload
	if err := job.Read(&payload); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(payload.ID)
	if !valid {
		return nil, fault.New(fault.Internal, "", "invalid "+job.Kind+" payload")
	}
	return findDeliverable(ctx, id)
}

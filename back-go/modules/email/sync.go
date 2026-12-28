package email

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/mailboxes"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/payload"
)

const (
	dispatchJob = "email.sync"
	mailboxJob  = "email.sync.mailbox"

	mostDispatched = 200
	firstPause     = 5 * time.Minute
	longestPause   = 6 * time.Hour
)

func number(name string, usual, least, most int) int {
	written, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil || written < least || written > most {
		return usual
	}
	return written
}

type syncPayload struct {
	MailboxID string `json:"mailbox_id"`
	UserID    string `json:"user_id"`
}

func syncJobOf(mailboxID, ownerID string) jobs.Job {
	return jobs.Job{Kind: mailboxJob, Payload: syncPayload{mailboxID, ownerID}, UniqueKey: mailboxJob + ":" + mailboxID, MaxAttempts: 3}
}

func dispatchSync(ctx context.Context, _ jobs.Reserved) error {
	interval := time.Duration(number("EMAIL_SYNC_INTERVAL_MINUTES", 5, 1, 1440)) * time.Minute
	due, err := dueMailboxes(ctx, clock.Now().Add(-interval), mostDispatched)
	if err != nil {
		return err
	}
	for _, mailbox := range due {
		if _, err := jobs.EnqueueNow(ctx, syncJobOf(mailbox.id, mailbox.ownerID)); err != nil {
			return err
		}
	}
	return nil
}

func runSync(ctx context.Context, job jobs.Reserved) error {
	var wanted syncPayload
	if err := job.Read(&wanted); err != nil {
		return err
	}
	if _, valid := clock.ParseID(wanted.MailboxID); !valid {
		return fault.New(fault.Validation, "", "invalid mailbox id")
	}
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	scope, err := app.LoadScope(ctx, wanted.UserID)
	if err != nil || scope == nil {
		return err
	}
	ctx = access.With(ctx, scope)
	mailbox, err := findMailbox(ctx, wanted.MailboxID)
	if err != nil || mailbox == nil || mailbox.ownerID != wanted.UserID || mailbox.Status == disconnected {
		return err
	}
	provider, account, err := accountOf(ctx, mailbox)
	if provider == nil {
		reason := "the mail provider is not available"
		return saveState(ctx, mailbox.ID, broken, &reason)
	}
	if err != nil {
		return err
	}
	return synchronize(ctx, mailbox, provider, account)
}

func synchronize(ctx context.Context, mailbox *Mailbox, provider *mailboxes.Provider, account *mailboxes.Account) error {
	started := clock.Now()
	if err := saveProgress(ctx, mailbox.ID, &progress{status: syncing, startedAt: &started}); err != nil {
		return err
	}
	reader, err := newImporter(ctx, mailbox)
	if err != nil {
		return err
	}
	wanted := &mailboxes.Sync{Cursor: mailbox.cursor, Since: started.AddDate(0, 0, -mailbox.HistoryDays), Limit: number("EMAIL_SYNC_BATCH_SIZE", 50, 1, 500)}
	more := false
	for range number("EMAIL_SYNC_MAX_BATCHES", 10, 1, 100) {
		batch, err := provider.Sync(ctx, account, wanted)
		if err != nil {
			return failSync(ctx, mailbox.ID, err)
		}
		if batch.Refreshed != nil {
			if err := keepCredentials(ctx, mailbox.ID, batch.Refreshed); err != nil {
				return err
			}
			account.Credentials = batch.Refreshed
		}
		for index := range batch.Messages {
			if err := reader.importOne(ctx, &batch.Messages[index]); err != nil {
				return err
			}
		}
		if wanted.Cursor, err = encodedCursor(batch.Cursor); err != nil {
			return err
		}
		if err := saveProgress(ctx, mailbox.ID, &progress{status: syncing, startedAt: &started, cursor: wanted.Cursor}); err != nil {
			return err
		}
		if more = batch.More; !more {
			break
		}
	}
	if err := clearFailure(ctx, mailbox.ID); err != nil {
		return err
	}
	finished := &progress{status: active}
	if !more {
		now := clock.Now()
		finished.syncedAt = &now
	}
	return saveProgress(ctx, mailbox.ID, finished)
}

func encodedCursor(cursor any) (json.RawMessage, error) {
	written, err := payload.Encode(cursor)
	return json.RawMessage(written), err
}

func pauseAfter(failures int) time.Duration { return min(firstPause<<min(failures, 10), longestPause) }

func failSync(ctx context.Context, mailboxID string, cause error) error {
	var refused *mailboxes.Failure
	if !errors.As(cause, &refused) {
		refused = mailboxes.Fail(mailboxes.Unexpected, "%s", fault.From(cause).Public())
	}
	known, err := lastFailure(ctx, mailboxID)
	if err != nil {
		return err
	}
	var retryAfter *time.Time
	if refused.Reason != mailboxes.Authentication {
		at := clock.Now().Add(pauseAfter(cmp.Or(known, new(syncFailure)).failures))
		retryAfter = &at
	}
	if err := recordFailure(ctx, mailboxID, string(refused.Reason), retryAfter); err != nil {
		return err
	}
	slog.Warn("mailbox synchronization failed", "mailbox_id", mailboxID, "kind", refused.Reason)
	return saveState(ctx, mailboxID, broken, statusReason(refused))
}

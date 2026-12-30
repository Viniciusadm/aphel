package approvals

import (
	"context"
	"log/slog"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/jobs"
)

const (
	overdueJob      = "approvals.overdue"
	cleanupConsumer = "approvals.cleanup"
	overdueAtOnce   = 200
	recordDeleted   = "record_deleted"
)

func isDeletion(event string) bool {
	position := strings.LastIndex(event, ".")
	return position >= 0 && event[position+1:] == "deleted" && !strings.HasPrefix(event, "approval")
}

func bySystem(ctx context.Context) context.Context { return access.With(ctx, access.System()) }

func cleanUp(ctx context.Context, event change.Event) error {
	if event.Record == nil {
		return nil
	}
	return transaction(bySystem(ctx), func(ctx context.Context, tx *database.Tx) error {
		_, err := gate{}.CancelOpen(bySystem(ctx), tx, *event.Record, recordDeleted)
		return err
	})
}

func flagOverdue(ctx context.Context, _ jobs.Reserved) error {
	ctx = bySystem(ctx)
	now, flagged := clock.Now(), 0
	late, err := overdue(ctx, now)
	if err != nil {
		return err
	}
	for index := range late {
		one, waiting := &late[index], []string{}
		for _, known := range one.Approvers {
			if known.Step == one.Step && known.Decision == nil {
				waiting = append(waiting, known.UserID)
			}
		}
		err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			marked, err := one.markOverdue(ctx, tx, now)
			if err != nil || !marked {
				return err
			}
			flagged++
			return one.publish(ctx, tx, eventOverdue, happening{step: one.Step, approvers: waiting, changes: []change.Field{{Field: "overdue", New: true}}})
		})
		if err != nil {
			return err
		}
	}
	if flagged > 0 {
		slog.InfoContext(ctx, "overdue approval requests flagged", "notified", flagged)
	}
	return nil
}

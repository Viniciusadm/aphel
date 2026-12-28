package certificates

import (
	"context"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/jobs"
	"aphel/tenant"
)

const (
	expiringJob = "certificates.expiring"
	day         = 24 * time.Hour
	firstNotice = 30
)

var notices = []int{0, 1, 7, 15, firstNotice}

func (c *certificate) daysLeft(now time.Time) int { return int(c.NotAfter.Sub(now) / day) }

func (c *certificate) status() string {
	now := clock.Now()
	switch {
	case !c.NotAfter.After(now):
		return "expired"
	case c.daysLeft(now) <= firstNotice:
		return "expiring"
	}
	return "ok"
}

func (c *certificate) notice(now time.Time) (threshold, left int, due bool) {
	left = max(c.daysLeft(now), 0)
	for _, threshold = range notices {
		if left <= threshold {
			return threshold, left, c.NotifiedDays == nil || *c.NotifiedDays > threshold
		}
	}
	return 0, left, false
}

func notifyExpiring(ctx context.Context, _ jobs.Reserved) error {
	ctx = access.With(ctx, access.System())
	now := clock.Now()
	found, err := expiringUntil(ctx, now.Add(firstNotice*day))
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	for index := range found {
		row := &found[index]
		threshold, left, due := row.notice(now)
		if !due {
			continue
		}
		event := eventExpiring
		if left == 0 {
			event = eventExpired
		}
		if err := db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			if err := row.announce(ctx, tx, event, map[string]any{"days_left": left}); err != nil {
				return err
			}
			return markNotified(ctx, tx, row.ID, threshold)
		}); err != nil {
			return err
		}
	}
	return nil
}

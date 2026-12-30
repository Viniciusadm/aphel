package notifications

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/notifications"
	"aphel/jobs"
	"aphel/mail"
	"aphel/period"
)

const (
	digestJob = "notification.daily_digest"
	purgeJob  = "notifications.purge"

	morning   = 8
	mostLines = 20

	keepRead   = 90 * 24 * time.Hour
	keepUnread = 365 * 24 * time.Hour
)

func sendDigests(ctx context.Context, _ jobs.Reserved) error {
	definition, err := notifications.FindKind(ctx, notifications.DailyDigest)
	if err != nil || definition == nil {
		return err
	}
	subscribers, err := findSubscribers(ctx, definition, notifications.Email)
	if err != nil {
		return err
	}
	for _, userID := range subscribers {
		if err := sendDigest(ctx, userID, clock.Now()); err != nil {
			return err
		}
	}
	return nil
}

func sendDigest(ctx context.Context, userID string, now time.Time) error {
	zone, err := directory{}.UserZone(ctx, userID)
	if err != nil || now.In(zone).Hour() < morning {
		return err
	}
	today := period.LocalDay(now, zone)
	tasks, err := directory{}.OpenTasksDue(ctx, &userID, period.StartOfDay(zone, today), period.StartOfDay(zone, today.AddDate(0, 0, 1)))
	if err != nil || len(tasks) == 0 {
		return err
	}
	digest := &notifications.Digest{Count: len(tasks), More: max(len(tasks)-mostLines, 0)}
	for _, task := range tasks[:min(len(tasks), mostLines)] {
		digest.Lines = append(digest.Lines, task.DueAt.In(zone).Format("15:04")+" — "+task.Title)
	}
	link, date := "/tasks", today.Format(time.DateOnly)
	title, body := renderDigest(digest, mail.Portuguese)
	_, err = delivery{}.Dispatch(ctx, notifications.Intent{
		Recipient: userID, Kind: notifications.DailyDigest, Title: title, Body: &body, Link: &link,
		Data: map[string]any{"date": date, "count": len(tasks)}, DedupeKey: "daily_digest:" + date,
		Localized: &notifications.Localized{Digest: digest},
	})
	return err
}

func purge(ctx context.Context, _ jobs.Reserved) error {
	now := clock.Now()
	return forget(ctx, now.Add(-keepRead), now.Add(-keepUnread))
}

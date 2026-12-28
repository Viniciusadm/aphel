package email

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/tenant"
)

func trackingSettings(ctx context.Context) (*TrackingSettings, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (found TrackingSettings, err error) {
		return found, row.Scan(&found.OpensEnabled, &found.ClicksEnabled, &found.DefaultOn)
	}, "SELECT opens_enabled, clicks_enabled, default_on FROM email_tracking_settings WHERE id = 1")
	if err == nil && found == nil {
		found = new(TrackingSettings)
	}
	return found, err
}

func saveTracking(ctx context.Context, tx *database.Tx, settings *TrackingSettings) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO email_tracking_settings (id, opens_enabled, clicks_enabled, default_on, updated_by, updated_at) VALUES (1, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE opens_enabled = VALUES(opens_enabled), clicks_enabled = VALUES(clicks_enabled), default_on = VALUES(default_on), "+
		"updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)", settings.OpensEnabled, settings.ClicksEnabled, settings.DefaultOn, scope.UserID, clock.Now())
	return err
}

func everyObjection(ctx context.Context) ([]Objection, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return objected.Select(ctx, db, "ORDER BY created_at DESC, id DESC")
}

func findObjection(ctx context.Context, id string) (*Objection, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return objected.Find(ctx, db, id)
}

func anyObjection(ctx context.Context, hashes []string) (bool, error) {
	if len(hashes) == 0 {
		return false, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.SelectFirst(ctx, db, database.Value[int],
		database.NewStatement("SELECT 1 FROM email_tracking_objections WHERE address_hash IN ").AddList(hashes).Add(" LIMIT 1"))
	return found != nil, err
}

func replaceLinks(ctx context.Context, tx *database.Tx, messageID string, urls []string) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM email_tracked_links WHERE message_id = ?", messageID); err != nil || len(urls) == 0 {
		return err
	}
	statement := database.NewStatement("INSERT INTO email_tracked_links (id, message_id, position, url, created_at) VALUES ")
	now := clock.Now()
	for position, address := range urls {
		separate(statement, position).Add("(?, ?, ?, ?, ?)", clock.NewID(), messageID, position, address, now)
	}
	_, err := database.Run(ctx, tx, statement)
	return err
}

func trackedLink(ctx context.Context, messageID string, position int) (*string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, database.Value[string], "SELECT url FROM email_tracked_links WHERE message_id = ? AND position = ?", messageID, position)
}

package followers

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/database"
	"aphel/record"
	"aphel/redaction"
	"aphel/tenant"
)

type follower struct {
	userID, name, origin string
	moment               time.Time
}

type followed struct {
	record change.Ref
	origin string
	moment time.Time
}

func findFollowers(ctx context.Context, subject change.Ref) ([]follower, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found follower, err error) {
		return found, row.Scan(&found.userID, &found.name, &found.origin, &found.moment)
	}, "SELECT f.user_id, u.display_name, f.origin, f.created_at FROM record_followers f JOIN users u ON u.id = f.user_id "+
		"WHERE f.record_type = ? AND f.record_id = ? AND u.status = 'active' ORDER BY f.created_at, f.id", subject.Type, subject.ID)
}

func findFollowerIDs(ctx context.Context, subject change.Ref) ([]string, error) {
	found, err := findFollowers(ctx, subject)
	ids := make([]string, len(found))
	for index := range found {
		ids[index] = found[index].userID
	}
	return ids, err
}

func execute(ctx context.Context, statement string, arguments ...any) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, statement, arguments...)
	return err
}

func addFollower(ctx context.Context, subject change.Ref, userID, origin string, moment time.Time) error {
	return execute(ctx, "INSERT IGNORE INTO record_followers (id, record_type, record_id, user_id, origin, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		clock.NewID(), subject.Type, subject.ID, userID, origin, moment)
}

func removeFollower(ctx context.Context, subject change.Ref, userID string) error {
	return execute(ctx, "DELETE FROM record_followers WHERE record_type = ? AND record_id = ? AND user_id = ?", subject.Type, subject.ID, userID)
}

func findFollowed(ctx context.Context, userID, kind string) ([]followed, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT record_type, record_id, origin, created_at FROM record_followers WHERE user_id = ?", userID)
	if kind != "" {
		statement.Add(" AND record_type = ?", kind)
	}
	return database.Select(ctx, db, func(row database.Row) (found followed, err error) {
		return found, row.Scan(&found.record.Type, &found.record.ID, &found.origin, &found.moment)
	}, statement.Add(" ORDER BY created_at DESC, id DESC LIMIT ?", mostFollowed))
}

func followsOwned(ctx context.Context, userID string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	enabled, err := database.First(ctx, db, database.Value[bool], "SELECT auto_follow_owned FROM follower_settings WHERE user_id = ?", userID)
	return enabled != nil && *enabled, err
}

func saveSettings(ctx context.Context, userID string, follows bool) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		_, err := database.Exec(ctx, tx, "INSERT INTO follower_settings (user_id, auto_follow_owned) VALUES (?, ?) ON DUPLICATE KEY UPDATE auto_follow_owned = VALUES(auto_follow_owned)", userID, follows)
		if err != nil || follows {
			return err
		}
		_, err = database.Exec(ctx, tx, "DELETE FROM record_followers WHERE user_id = ? AND origin = ?", userID, asOwner)
		return err
	})
}

func findOwner(ctx context.Context, entity *record.Entity, id string) (*string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("SELECT "+database.Quote(entity.OwnerColumn)+" FROM "+database.Quote(entity.Table)+" WHERE id = ?", id)
	if entity.DeletedColumn != "" {
		statement.Add(" AND " + database.Quote(entity.DeletedColumn) + " IS NULL")
	}
	found, err := database.SelectFirst(ctx, db, database.Value[*string], statement)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

type activity struct{}

func (activity) Followed(ctx context.Context, userID string, targets []dashboard.Target) (map[dashboard.Target]bool, error) {
	found := map[dashboard.Target]bool{}
	if len(targets) == 0 {
		return found, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	subjects := make([]change.Ref, len(targets))
	for index, target := range targets {
		subjects[index] = change.Ref{Type: target.RecordType, ID: target.RecordID}
	}
	statement := database.NewStatement("SELECT record_type, record_id FROM record_followers WHERE user_id = ? AND ", userID)
	redaction.AddRefs(statement, "record_type", "record_id", subjects)
	_, err = database.Select(ctx, db, func(row database.Row) (target dashboard.Target, err error) {
		err = row.Scan(&target.RecordType, &target.RecordID)
		found[target] = true
		return target, err
	}, statement)
	return found, err
}

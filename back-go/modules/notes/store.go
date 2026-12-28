package notes

import (
	"context"
	"time"

	"aphel/change"
	"aphel/contracts/notes"
	"aphel/database"
	"aphel/files"
	"aphel/records"
	"aphel/tenant"
)

const (
	columns = "SELECT n.id, n.author_id, au.display_name, n.record_type, n.record_id, n.parent_id, n.body, n.visibility, n.pinned, n.created_at, n.updated_at, "
	joined  = " FROM notes n LEFT JOIN users au ON au.id = n.author_id WHERE "

	counted   = columns + "(SELECT COUNT(*) FROM notes r WHERE r.parent_id = n.id AND r.deleted_at IS NULL)" + joined
	uncounted = columns + "0" + joined
)

func scan(row database.Row) (found note, err error) {
	var authorID, authorName *string
	err = row.Scan(&found.id, &authorID, &authorName, &found.record.Type, &found.record.ID, &found.parentID, &found.Body, &found.Visibility,
		&found.Pinned, &found.createdAt, &found.updatedAt, &found.replies)
	if authorID != nil && authorName != nil {
		found.author = &files.User{ID: *authorID, Name: *authorName}
	}
	return found, err
}

func findNote(ctx context.Context, id string) (*note, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scan, counted+"n.id = ? AND n.deleted_at IS NULL", id)
}

func findDeleted(ctx context.Context, id string, since time.Time) (*note, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, scan, counted+"n.id = ? AND n.deleted_at >= ?", id, since)
}

func findOfRecord(ctx context.Context, userID string, subject change.Ref, parentID *string, offset, limit int) ([]note, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	filter, order := "n.record_type = ? AND n.record_id = ? AND n.deleted_at IS NULL AND (n.visibility = 'team' OR n.author_id = ?) AND ", " ORDER BY n.created_at, n.id"
	arguments := []any{subject.Type, subject.ID, userID}
	if parentID == nil {
		filter, order = filter+"n.parent_id IS NULL", " ORDER BY n.pinned DESC, n.created_at DESC, n.id DESC"
	} else {
		filter, arguments = filter+"n.parent_id = ?", append(arguments, *parentID)
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM notes n WHERE "+filter, arguments...)
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := database.All(ctx, db, scan, counted+filter+order+" LIMIT ? OFFSET ?", append(arguments, limit, offset)...)
	return found, *total, err
}

func insert(ctx context.Context, tx *database.Tx, added *note, now time.Time) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO notes (id, author_id, record_type, record_id, parent_id, body, visibility, pinned, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		added.id, records.Creator(ctx), added.record.Type, added.record.ID, added.parentID, added.Body, added.Visibility, added.Pinned, now, now)
	return err
}

func save(ctx context.Context, tx *database.Tx, changed *note, updatedAt time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE notes SET body = ?, visibility = ?, pinned = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL",
		changed.Body, changed.Visibility, changed.Pinned, updatedAt, changed.id)
	return err
}

func markDeleted(ctx context.Context, tx *database.Tx, id string) (bool, error) {
	changed, err := database.Exec(ctx, tx, "UPDATE notes SET deleted_at = UTC_TIMESTAMP(6), updated_at = updated_at WHERE id = ? AND deleted_at IS NULL", id)
	return changed == 1, err
}

func markRestored(ctx context.Context, tx *database.Tx, id string) (bool, error) {
	changed, err := database.Exec(ctx, tx, "UPDATE notes SET deleted_at = NULL, updated_at = updated_at WHERE id = ? AND deleted_at IS NOT NULL", id)
	return changed == 1, err
}

func belongsToAny(ctx context.Context, userID string, teamIDs []string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.SelectFirst(ctx, db, database.Value[int],
		database.NewStatement("SELECT 1 FROM team_memberships WHERE user_id = ? AND team_id IN ", userID).AddList(teamIDs).Add(" LIMIT 1"))
	return found != nil, err
}

func countActive(ctx context.Context, userIDs []string) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	found, err := database.SelectFirst(ctx, db, database.Value[int],
		database.NewStatement("SELECT COUNT(*) FROM users WHERE status = 'active' AND id IN ").AddList(userIDs))
	if err != nil || found == nil {
		return 0, err
	}
	return *found, nil
}

func isTeamNote(ctx context.Context, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[int], "SELECT 1 FROM notes WHERE id = ? AND deleted_at IS NULL AND visibility = ?", id, notes.Team)
	return found != nil, err
}

func deleteOfRecord(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM notes WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

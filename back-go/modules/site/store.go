package site

import (
	"context"
	"slices"
	"time"

	"aphel/database"
	"aphel/tenant"
)

const (
	invalidationsTable = "site_cache_invalidations"
	redirectsTable     = "site_redirects"
	pathsTable         = "site_path_redirects"
	previewsTable      = "site_previews"
	lockTable          = "site_path_lock"

	redirectColumns = "SELECT id, record_type, field, old_value, new_value, created_at FROM " + redirectsTable
)

type invalidation struct {
	id  uint64
	tag string
}

func queueInvalidation(ctx context.Context, q database.Querier, tags ...string) error {
	if len(tags) == 0 {
		return nil
	}
	statement := "INSERT INTO " + invalidationsTable + " (tag) VALUES (?)"
	for range tags[1:] {
		statement += ", (?)"
	}
	_, err := database.Exec(ctx, q, statement, database.Arguments(tags)...)
	return err
}

func newestInvalidation(ctx context.Context) (*uint64, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, database.Value[uint64], "SELECT COALESCE(MAX(id), 0) FROM "+invalidationsTable)
}

func invalidationsAfter(ctx context.Context, last uint64, most int) ([]invalidation, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found invalidation, err error) {
		return found, row.Scan(&found.id, &found.tag)
	}, "SELECT id, tag FROM "+invalidationsTable+" WHERE id > ? ORDER BY id LIMIT ?", last, most)
}

func invalidate(ctx context.Context, tags ...string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if err := queueInvalidation(ctx, db, tags...); err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM "+invalidationsTable+" WHERE created_at < NOW(6) - INTERVAL 1 DAY LIMIT 1000")
	return err
}

type recordRedirect struct {
	id                   uint64
	kind, field, old, to string
	createdAt            time.Time
}

func scanRedirect(row database.Row) (found recordRedirect, err error) {
	return found, row.Scan(&found.id, &found.kind, &found.field, &found.old, &found.to, &found.createdAt)
}

func recordRedirects(ctx context.Context, most int) ([]recordRedirect, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scanRedirect, redirectColumns+" ORDER BY created_at DESC, id DESC LIMIT ?", most)
}

func deleteRecordRedirect(ctx context.Context, tx *database.Tx, id int) (*recordRedirect, error) {
	found, err := database.First(ctx, tx, scanRedirect, redirectColumns+" WHERE id = ? FOR UPDATE", id)
	if err == nil && found != nil {
		_, err = database.Exec(ctx, tx, "DELETE FROM "+redirectsTable+" WHERE id = ?", id)
	}
	return found, err
}

func saveRecordMove(ctx context.Context, kind, field, old, to string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+redirectsTable+" WHERE record_type = ? AND field = ? AND old_value = ?", kind, field, to); err != nil {
			return err
		}
		if _, err := database.Exec(ctx, tx, "UPDATE "+redirectsTable+" SET new_value = ? WHERE record_type = ? AND field = ? AND new_value = ?", to, kind, field, old); err != nil {
			return err
		}
		_, err := database.Exec(ctx, tx, "INSERT INTO "+redirectsTable+" (record_type, field, old_value, new_value) VALUES (?, ?, ?, ?) "+
			"ON DUPLICATE KEY UPDATE new_value = VALUES(new_value), created_at = CURRENT_TIMESTAMP(6)", kind, field, old, to)
		return err
	})
}

func movedValue(ctx context.Context, kind, field, value string) (*string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, database.Value[string],
		"SELECT new_value FROM "+redirectsTable+" WHERE record_type = ? AND field = ? AND old_value = ?", kind, field, value)
}

type pathRedirect struct {
	ID        uint64 `json:"id"`
	Source    string `json:"source_path"`
	Target    string `json:"target"`
	Permanent bool   `json:"permanent"`
	CreatedAt string `json:"created_at"`
}

func pathRedirects(ctx context.Context, most int) ([]pathRedirect, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, func(row database.Row) (found pathRedirect, err error) {
		var created time.Time
		err = row.Scan(&found.ID, &found.Source, &found.Target, &found.Permanent, &created)
		found.CreatedAt = secondsText(created)
		return found, err
	}, "SELECT id, source_path, target, permanent, created_at FROM "+pathsTable+" ORDER BY created_at DESC, id DESC LIMIT ?", most)
	return append([]pathRedirect{}, found...), err
}

func pathRedirected(ctx context.Context, tx *database.Tx, source string) (bool, error) {
	return database.Exists(ctx, tx, "SELECT id FROM "+pathsTable+" WHERE source_path = ? FOR UPDATE", source)
}

func insertPathRedirect(ctx context.Context, tx *database.Tx, source, target string, permanent bool) (uint64, error) {
	if _, err := database.Exec(ctx, tx, "INSERT INTO "+pathsTable+" (source_path, target, permanent) VALUES (?, ?, ?)", source, target, permanent); err != nil {
		return 0, err
	}
	id, err := database.First(ctx, tx, database.Value[uint64], "SELECT LAST_INSERT_ID()")
	if err != nil {
		return 0, err
	}
	return *id, nil
}

func scanPath(row database.Row) (found pathRedirect, err error) {
	return found, row.Scan(&found.Source, &found.Target, &found.Permanent)
}

func deletePathRedirect(ctx context.Context, tx *database.Tx, id int) (*pathRedirect, error) {
	found, err := database.First(ctx, tx, scanPath, "SELECT source_path, target, permanent FROM "+pathsTable+" WHERE id = ? FOR UPDATE", id)
	if err == nil && found != nil {
		_, err = database.Exec(ctx, tx, "DELETE FROM "+pathsTable+" WHERE id = ?", id)
	}
	return found, err
}

func pathRedirectFrom(ctx context.Context, sources ...string) (found *pathRedirect, position int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	known, place := database.Arguments(sources), "FIELD(source_path, "+database.Marks(len(sources))+")"
	found, err = database.First(ctx, db, func(row database.Row) (found pathRedirect, err error) {
		return found, row.Scan(&position, &found.Source, &found.Target, &found.Permanent)
	}, "SELECT "+place+" - 1, source_path, target, permanent FROM "+pathsTable+" WHERE source_path IN ("+database.Marks(len(sources))+") ORDER BY "+place+" LIMIT 1",
		slices.Concat(known, known, known)...)
	return found, position, err
}

func lockPaths(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exists(ctx, tx, "SELECT id FROM "+lockTable+" WHERE id = 1 FOR UPDATE")
	return err
}

type storedPreview struct {
	theme, kind, record, fields, path *string
}

func createPreview(ctx context.Context, digest string, preview storedPreview) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, db, "DELETE FROM "+previewsTable+" WHERE expires_at < NOW(6)"); err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO "+previewsTable+" (token_hash, theme, record_type, record_id, draft_fields, target_path, expires_at) "+
		"VALUES (?, ?, ?, ?, ?, ?, NOW(6) + INTERVAL ? MINUTE)", digest, preview.theme, preview.kind, preview.record, preview.fields, preview.path, previewMinutes)
	return err
}

func livePreview(ctx context.Context, digest string) (*storedPreview, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found storedPreview, err error) {
		return found, row.Scan(&found.theme, &found.kind, &found.record, &found.fields, &found.path)
	}, "SELECT theme, record_type, record_id, draft_fields, target_path FROM "+previewsTable+" WHERE token_hash = ? AND expires_at > NOW(6)", digest)
}

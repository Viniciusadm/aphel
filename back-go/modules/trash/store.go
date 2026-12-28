package trash

import (
	"context"
	"strings"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/httpapi"
	"aphel/tenant"
)

const nothing = "CAST(NULL AS CHAR CHARACTER SET utf8mb4) COLLATE utf8mb4_unicode_ci"

func text(column string) string {
	return "CAST(" + database.Column("r", column) + " AS CHAR CHARACTER SET utf8mb4) COLLATE utf8mb4_unicode_ci"
}

func (s *source) subtitle() string {
	if len(s.subtitles) == 0 {
		return nothing
	}
	texts := make([]string, len(s.subtitles))
	for index, column := range s.subtitles {
		texts[index] = text(column)
	}
	return "COALESCE(" + strings.Join(texts, ", ") + ")"
}

func (s *source) selection(statement *database.Statement, scope *access.Scope, search string) {
	entity := s.entity
	deleted, owned, joined := database.Column("r", entity.DeletedColumn), "CAST(NULL AS CHAR)", "FALSE"
	if entity.OwnerColumn != "" {
		owned = database.Column("r", entity.OwnerColumn)
		joined = "u.id = " + owned
	}
	statement.Add("SELECT _utf8mb4'" + entity.Type + "' COLLATE utf8mb4_unicode_ci AS record_type, r.id, " + text(s.title) + " AS title, " + s.subtitle() + " AS subtitle, " +
		owned + " AS owner_id, u.display_name AS owner_name, " + deleted + " AS deleted_at FROM " + database.Quote(entity.Table) + " r LEFT JOIN users u ON " + joined +
		" WHERE " + deleted + " IS NOT NULL")
	entity.Restrict(statement, scope, s.visible, "r")
	for _, hidden := range s.hiding {
		hidden.Hide(statement, entity, "r")
	}
	if search != "" {
		statement.Add(" AND ").AddLike(text(s.title), search)
	}
}

func scan(row database.Row) (found item, err error) {
	var title, ownerID, ownerName *string
	if err := row.Scan(&found.RecordType, &found.ID, &title, &found.Subtitle, &ownerID, &ownerName, &found.DeletedAt); err != nil {
		return found, err
	}
	if title != nil {
		found.Title = *title
	}
	if ownerID != nil {
		found.Owner = &owner{*ownerID, ownerName}
	}
	return found, nil
}

func discarded(ctx context.Context, scope *access.Scope, sources []source, search string, page httpapi.Page) ([]item, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	united := func(start string) *database.Statement {
		statement := database.NewStatement(start + " FROM (")
		for index := range sources {
			if index > 0 {
				statement.Add(" UNION ALL ")
			}
			statement.Add("(")
			sources[index].selection(statement, scope, search)
			statement.Add(")")
		}
		return statement.Add(") trash")
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], united("SELECT COUNT(*)"))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, scan, united("SELECT *").Add(" ORDER BY deleted_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func (s *source) find(ctx context.Context, scope *access.Scope, id string) (*item, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	statement := database.NewStatement("")
	s.selection(statement, scope, "")
	return database.SelectFirst(ctx, db, scan, statement.Add(" AND r.id = ?", id))
}

func (s *source) expired(ctx context.Context, before time.Time, skipped []string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	deleted := database.Column("r", s.entity.DeletedColumn)
	statement := database.NewStatement("SELECT r.id FROM "+database.Quote(s.entity.Table)+" r WHERE "+deleted+" IS NOT NULL AND "+deleted+" < ?", before)
	s.entity.Parted(statement, "r")
	if len(skipped) > 0 {
		statement.Add(" AND r.id NOT IN ").AddList(skipped)
	}
	return database.Select(ctx, db, database.Value[string], statement.Add(" ORDER BY "+deleted+", r.id LIMIT ?", purgedAtOnce))
}

func retention(ctx context.Context) (uint32, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	days, err := database.First(ctx, db, database.Value[uint32], "SELECT retention_days FROM trash_settings WHERE id = 1")
	if err != nil || days == nil {
		return usualDays, err
	}
	return *days, nil
}

func keepFor(ctx context.Context, tx *database.Tx, days uint32) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO trash_settings (id, retention_days) VALUES (1, ?) ON DUPLICATE KEY UPDATE retention_days = VALUES(retention_days)", days)
	return err
}

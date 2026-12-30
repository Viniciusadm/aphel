package email

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

var (
	blocklist = table.New[Block]("email_blocklist")
	templates = table.New[Template]("email_templates")
	objected  = table.New[Objection]("email_tracking_objections")
)

func captureSettings(ctx context.Context) (*CaptureSettings, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (found CaptureSettings, err error) {
		return found, row.Scan(&found.CreateContacts, &found.CreateCompanies, &found.LinkOpenDeals, &found.HistoryDays)
	}, "SELECT create_contacts, create_companies, link_open_deals, initial_history_days FROM email_capture_settings WHERE id = 1")
	if err == nil && found == nil {
		found = &CaptureSettings{LinkOpenDeals: true, HistoryDays: defaultHistory}
	}
	return found, err
}

func saveCapture(ctx context.Context, tx *database.Tx, settings *CaptureSettings) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO email_capture_settings (id, create_contacts, create_companies, link_open_deals, initial_history_days, updated_by, updated_at) "+
		"VALUES (1, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE create_contacts = VALUES(create_contacts), create_companies = VALUES(create_companies), "+
		"link_open_deals = VALUES(link_open_deals), initial_history_days = VALUES(initial_history_days), updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)",
		settings.CreateContacts, settings.CreateCompanies, settings.LinkOpenDeals, settings.HistoryDays, scope.UserID, clock.Now())
	return err
}

func everyBlock(ctx context.Context) ([]Block, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return blocklist.Select(ctx, db, "ORDER BY kind, value")
}

func findBlock(ctx context.Context, id string) (*Block, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return blocklist.Find(ctx, db, id)
}

func blockOf(ctx context.Context, kind, value string) (*Block, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return blocklist.First(ctx, db, "WHERE kind = ? AND value = ?", kind, value)
}

func templatesFor(ctx context.Context, reach, viewer, kind string) ([]Template, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	condition, arguments := "WHERE (scope = 'organization' OR owner_id = ?)", []any{viewer}
	switch reach {
	case ofOrganization:
		condition, arguments = "WHERE scope = 'organization'", nil
	case personal:
		condition = "WHERE scope = 'personal' AND owner_id = ?"
	}
	if kind != "" {
		condition, arguments = condition+" AND (record_type IS NULL OR record_type = ?)", append(arguments, kind)
	}
	found, err := templates.Select(ctx, db, condition+" ORDER BY scope, name, id", arguments...)
	return append([]Template{}, found...), err
}

func findTemplate(ctx context.Context, id string) (*Template, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return templates.Find(ctx, db, id)
}

func similarKeys(ctx context.Context, ownerKey, key string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT `key` FROM email_templates WHERE owner_key = ? AND LEFT(`key`, ?) = ?", ownerKey, len(key), key)
}

func templateKeys(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Pairs(ctx, db, "SELECT id, `key` FROM email_templates WHERE scope = 'organization'")
}

func templateIDs(ctx context.Context, tx *database.Tx) (map[string]string, error) {
	return database.Pairs(ctx, tx, "SELECT `key`, id FROM email_templates WHERE scope = 'organization'")
}

func senderOf(ctx context.Context, userID string) (name, address string, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", "", err
	}
	_, err = database.First(ctx, db, func(row database.Row) (found bool, err error) { return true, row.Scan(&name, &address) },
		"SELECT display_name, email FROM users WHERE id = ? LIMIT 1", userID)
	return name, address, err
}

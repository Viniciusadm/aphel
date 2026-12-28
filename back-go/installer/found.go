package installer

import (
	"context"

	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/migrate"
	"aphel/module"
	"aphel/organization/settings"
)

type Owner struct {
	ID       string
	Email    string
	Name     string
	Password string
}

func Found(ctx context.Context, tx *database.Tx, name string, preferences settings.Preferences, owner Owner) error {
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	if err := unclaimed(ctx, tx, " FOR UPDATE"); err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO organization_settings (id, name, locale, timezone, currency, installed_at) VALUES (1, ?, ?, ?, ?, CURRENT_TIMESTAMP(6))",
		name, preferences.Locale, preferences.Timezone, preferences.Currency)
	if err != nil {
		return err
	}
	admin, err := createRoles(ctx, tx, app)
	if err != nil {
		return err
	}
	now := clock.Now()
	_, err = database.Exec(ctx, tx, "INSERT INTO users (id, email, password_hash, display_name, status, role_id, joined_at, email_verified_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)",
		owner.ID, owner.Email, owner.Password, owner.Name, admin, now, now)
	if database.Duplicated(err) {
		return fault.New(fault.Conflict, "email_taken", "email is already registered")
	}
	if err != nil {
		return err
	}
	return migrate.SeedAll(ctx, tx, app)
}

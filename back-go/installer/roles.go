package installer

import (
	"context"
	"log/slog"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/module"
	"aphel/tenant"
)

type Configurator func(ctx context.Context, template string) error

var systemRoles = []struct{ key, name string }{
	{access.AdminRole, "Administrador"},
	{access.ManagerRole, "Gerente"},
	{access.MemberRole, "Colaborador"},
}

func createRoles(ctx context.Context, tx *database.Tx, app *module.App) (admin string, err error) {
	for _, role := range systemRoles {
		id := clock.NewID()
		if role.key == access.AdminRole {
			admin = id
		}
		if _, err := database.Exec(ctx, tx, "INSERT INTO roles (id, `key`, name, is_system) VALUES (?, ?, ?, TRUE)", id, role.key, role.name); err != nil {
			return "", err
		}
		grants := database.NewStatement("INSERT INTO role_permissions (role_id, permission, scope) VALUES ")
		separator := ""
		for _, definition := range app.Catalog() {
			if reach, granted := definition.Initial(role.key); granted {
				grants.Add(separator+"(?, ?, ?)", id, definition.Permission, reach.String())
				separator = ", "
			}
		}
		if separator == "" {
			continue
		}
		if _, err := database.Run(ctx, tx, grants); err != nil {
			return "", err
		}
	}
	return admin, nil
}

func (b *Business) save(ctx context.Context, tx *database.Tx) error {
	if b == nil {
		return nil
	}
	written, err := database.JSON(b)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE organization_settings SET settings = JSON_SET(COALESCE(settings, JSON_OBJECT()), '$.installer', CAST(? AS JSON)) WHERE id = 1", written)
	return err
}

type answers struct {
	Business
	Problem *string `json:"configuration_error"`
}

func stored(ctx context.Context) (*answers, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, database.Value[database.Stored[answers]], "SELECT JSON_EXTRACT(settings, '$.installer') FROM organization_settings WHERE id = 1")
	if err != nil || found == nil {
		return &answers{}, err
	}
	return &found.Value, nil
}

func applyRecorded(ctx context.Context, app *module.App, chosen *Blueprint) {
	err := chosen.apply(ctx, app)
	statement, arguments := "JSON_REMOVE(COALESCE(settings, JSON_OBJECT()), '$.installer.configuration_error')", []any(nil)
	if err != nil {
		slog.ErrorContext(ctx, "blueprint configuration failed", "error", err)
		statement, arguments = "JSON_SET(COALESCE(settings, JSON_OBJECT()), '$.installer.configuration_error', ?)", []any{err.Error()}
	}
	db, err := tenant.DB(ctx)
	if err == nil {
		_, err = database.Exec(ctx, db, "UPDATE organization_settings SET settings = "+statement+" WHERE id = 1", arguments...)
	}
	if err != nil {
		slog.ErrorContext(ctx, "could not record the blueprint configuration state", "error", err)
	}
}

func (b *Blueprint) apply(ctx context.Context, app *module.App) error {
	if b == nil {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	for _, role := range b.Roles {
		if err := role.create(ctx, db, app); err != nil {
			return err
		}
	}
	configurators, err := module.Extensions[Configurator](ctx)
	if err != nil {
		return err
	}
	for _, template := range b.Configuration.Packages {
		for _, configure := range configurators {
			if err := configure(ctx, template); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Role) create(ctx context.Context, db *database.DB, app *module.App) error {
	if _, err := database.Exec(ctx, db, "INSERT IGNORE INTO roles (id, `key`, name, is_system) VALUES (?, ?, ?, FALSE)", clock.NewID(), r.Key, r.Label); err != nil {
		return err
	}
	for _, permission := range r.Permissions {
		if app.Owner(access.Permission(permission)) == "" {
			continue
		}
		_, err := database.Exec(ctx, db, "INSERT IGNORE INTO role_permissions (role_id, permission, scope) SELECT id, ?, 'organization' FROM roles WHERE `key` = ?", permission, r.Key)
		if err != nil {
			return err
		}
	}
	return nil
}

package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/schema"
)

func Run(ctx context.Context, db *database.DB, app *module.App) error {
	if err := Apply(ctx, db, Kernel); err != nil {
		return err
	}
	err := db.Session(ctx, func(session *database.Session) error {
		return locked(ctx, session, "modules of "+db.Name(), func() error { return applyModules(ctx, session, app) })
	})
	if err != nil {
		return err
	}
	if err := schema.EnsureAll(ctx, db, app.Records()); err != nil {
		return err
	}
	for _, prepare := range module.Declared[module.Preparation](app) {
		if err := prepare(ctx, db); err != nil {
			return err
		}
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := SeedAll(ctx, tx, app); err != nil {
			return err
		}
		return syncRequired(ctx, tx, app)
	})
}

func SeedAll(ctx context.Context, tx *database.Tx, app *module.App) error {
	for _, seed := range module.Declared[module.Seed](app) {
		if err := seed(ctx, tx, app); err != nil {
			return err
		}
	}
	return nil
}

type moduleStep struct {
	key     string
	version int
}

func Checksum(migration module.Migration) string {
	sum := sha256.Sum256([]byte(migration.SQL))
	return hex.EncodeToString(sum[:])
}

func appliedSteps(ctx context.Context, q database.Querier) (map[moduleStep]string, error) {
	type row struct {
		step     moduleStep
		checksum string
	}
	found, err := database.All(ctx, q, func(stored database.Row) (one row, err error) {
		return one, stored.Scan(&one.step.key, &one.step.version, &one.checksum)
	}, "SELECT module_key, version, checksum FROM module_migrations")
	steps := make(map[moduleStep]string, len(found))
	for _, one := range found {
		steps[one.step] = one.checksum
	}
	return steps, err
}

func applyModules(ctx context.Context, session *database.Session, app *module.App) error {
	applied, err := appliedSteps(ctx, session)
	if err != nil {
		return err
	}
	for _, declared := range app.Modules() {
		for _, migration := range declared.Migrations {
			stored, known := applied[moduleStep{declared.Key, migration.Version}]
			if known && stored != Checksum(migration) {
				return fault.Newf(fault.Configuration, "", "module %s: migration %d was changed after being applied", declared.Key, migration.Version)
			}
			if known {
				continue
			}
			if err := applyStep(ctx, session, declared.Key, migration); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyStep(ctx context.Context, session *database.Session, key string, migration module.Migration) error {
	slog.InfoContext(ctx, "applying module migration", "module", key, "version", migration.Version, "description", migration.Description)
	if err := session.Script(ctx, migration.SQL); err != nil {
		return fault.Newf(fault.Persistence, "", "module %s migration %d failed: %v", key, migration.Version, err)
	}
	_, err := database.Exec(ctx, session, "INSERT INTO module_migrations (module_key, version, description, checksum) VALUES (?, ?, ?, ?)",
		key, migration.Version, migration.Description, Checksum(migration))
	return err
}

func Forget(ctx context.Context, db *database.DB, key string) error {
	_, err := database.Exec(ctx, db, "DELETE FROM module_migrations WHERE module_key = ?", key)
	return err
}

func syncRequired(ctx context.Context, tx *database.Tx, app *module.App) error {
	for _, declared := range app.Modules() {
		if !declared.Required {
			continue
		}
		inserted, err := database.Exec(ctx, tx, "INSERT IGNORE INTO installed_modules (module_key, enabled, settings, installed_version, enabled_at) "+
			"VALUES (?, TRUE, JSON_OBJECT(), ?, CURRENT_TIMESTAMP(6))", declared.Key, declared.Release())
		if err != nil {
			return err
		}
		if inserted > 0 {
			err = Grant(ctx, tx, declared)
		} else {
			_, err = database.Exec(ctx, tx, "UPDATE installed_modules SET enabled = TRUE, installed_version = ? WHERE module_key = ?", declared.Release(), declared.Key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func Grant(ctx context.Context, q database.Querier, declared module.Module) error {
	type key struct{ id, role string }
	var roles []key
	for _, definition := range declared.Permissions {
		if len(definition.Roles) == 0 {
			continue
		}
		if roles == nil {
			found, err := database.All(ctx, q, func(row database.Row) (one key, err error) {
				return one, row.Scan(&one.id, &one.role)
			}, "SELECT id, `key` FROM roles WHERE `key` IN ('admin', 'manager', 'member')")
			if err != nil || len(found) == 0 {
				return err
			}
			roles = found
		}
		for _, role := range roles {
			reach, granted := definition.GrantedTo(role.role)
			if !granted {
				continue
			}
			if err := insertGrant(ctx, q, role.id, access.Grant{Permission: definition.Permission, Reach: reach}); err != nil {
				return err
			}
		}
	}
	return nil
}

func insertGrant(ctx context.Context, q database.Querier, role string, grant access.Grant) error {
	_, err := database.Exec(ctx, q, "INSERT IGNORE INTO role_permissions (role_id, permission, scope) VALUES (?, ?, ?)",
		role, grant.Permission, grant.Reach.String())
	return err
}

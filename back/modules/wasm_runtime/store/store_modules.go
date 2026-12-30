package store

import (
	"context"

	"aphel/clock"
	"aphel/database"
)

type Holding struct {
	Module     string
	Holder     string
	WasEnabled bool
}

func Holders(ctx context.Context, q database.Querier) ([]Holding, error) {
	return database.All(ctx, q, func(row database.Row) (found Holding, err error) {
		return found, row.Scan(&found.Module, &found.Holder)
	},
		"SELECT c.module_key, p.name FROM plugins_module_conflicts c JOIN plugins_installed p ON p.plugin_key = c.plugin_key ORDER BY c.created_at")
}

func HeldBy(ctx context.Context, q database.Querier, plugin string) ([]Holding, error) {
	return database.All(ctx, q, func(row database.Row) (found Holding, err error) {
		return found, row.Scan(&found.Module, &found.WasEnabled)
	},
		"SELECT module_key, was_enabled FROM plugins_module_conflicts WHERE plugin_key = ?", plugin)
}

func EnabledBeforeOthers(ctx context.Context, q database.Querier, module, plugin string) (*bool, error) {
	found, err := database.First(ctx, q, database.Value[*bool], "SELECT MAX(was_enabled) FROM plugins_module_conflicts WHERE module_key = ? AND plugin_key <> ?", module, plugin)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

func Hold(ctx context.Context, q database.Querier, plugin, module string, wasEnabled bool) error {
	_, err := database.Exec(ctx, q, "INSERT INTO plugins_module_conflicts (plugin_key, module_key, was_enabled) VALUES (?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE was_enabled = VALUES(was_enabled)", plugin, module, wasEnabled)
	return err
}

func Release(ctx context.Context, q database.Querier, plugin, module string) (wasEnabled *bool, remaining int64, err error) {
	wasEnabled, err = database.First(ctx, q, database.Value[bool], "SELECT was_enabled FROM plugins_module_conflicts WHERE plugin_key = ? AND module_key = ?", plugin, module)
	if err != nil {
		return nil, 0, err
	}
	if _, err := database.Exec(ctx, q, "DELETE FROM plugins_module_conflicts WHERE plugin_key = ? AND module_key = ?", plugin, module); err != nil {
		return nil, 0, err
	}
	left, err := database.First(ctx, q, database.Value[int64], "SELECT COUNT(*) FROM plugins_module_conflicts WHERE module_key = ?", module)
	if err != nil || left == nil {
		return nil, 0, err
	}
	return wasEnabled, *left, nil
}

func RoleID(ctx context.Context, q database.Querier, key string) (*string, error) {
	return database.First(ctx, q, database.Value[string], "SELECT id FROM roles WHERE `key` = ?", key)
}

func CreateRole(ctx context.Context, tx *database.Tx, key, name string) (bool, error) {
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO roles (id, `key`, name, is_system) VALUES (?, ?, ?, FALSE)", clock.NewID(), key, name)
	return added > 0, err
}

func Grant(ctx context.Context, tx *database.Tx, role, permission, reach string) (int64, error) {
	return database.Exec(ctx, tx, "INSERT IGNORE INTO role_permissions (role_id, permission, scope) VALUES (?, ?, ?)", role, permission, reach)
}

func GrantEntityToSystemRoles(ctx context.Context, tx *database.Tx, recordType, reach string) (int64, error) {
	return database.Exec(ctx, tx, "INSERT IGNORE INTO role_permissions (role_id, permission, scope) SELECT r.id, CONCAT(?, '.', p.action), ? "+
		"FROM roles r JOIN (SELECT 'read' AS action UNION ALL SELECT 'create' UNION ALL SELECT 'update' UNION ALL SELECT 'delete' "+
		"UNION ALL SELECT 'archive' UNION ALL SELECT 'export') p WHERE r.is_system = TRUE "+
		"AND (r.`key` = 'manager' OR (r.`key` = 'member' AND p.action = 'read'))", recordType, reach)
}

func RolePermissions(ctx context.Context, q database.Querier, role string) ([]string, error) {
	return database.All(ctx, q, database.Value[string], "SELECT permission FROM role_permissions WHERE role_id = ?", role)
}

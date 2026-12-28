package permissions

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
)

type Registration struct {
	Permission  access.Permission
	Label       string
	Description *string
	Area        *string
	Roles       []string
	Replaces    []string
	Follows     []string
	Needs       []string
}

func Active(ctx context.Context, db *database.DB) ([]access.Definition, error) {
	return database.All(ctx, db, func(row database.Row) (access.Definition, error) {
		found := access.Definition{RecordScoped: true}
		var needs database.Stored[[]access.Permission]
		err := row.Scan(&found.Permission, &found.Label, &found.Description, &found.Area, &needs)
		found.Needs = slices.DeleteFunc(needs.Value, func(needed access.Permission) bool { return !needed.Valid() })
		return found, err
	}, "SELECT permission, label, description, area, needs FROM runtime_permissions WHERE is_active ORDER BY permission")
}

func GrantWhereHeld(ctx context.Context, tx *database.Tx, permission, held string) error {
	_, err := database.Exec(ctx, tx, "INSERT IGNORE INTO role_permissions (role_id, permission, scope) "+
		"SELECT role_id, ?, scope FROM role_permissions WHERE permission = ?", permission, held)
	return err
}

func Replace(ctx context.Context, tx *database.Tx, owner string, wanted []Registration, active bool) error {
	tx.AfterCommit(module.Changed)
	previous, err := database.All(ctx, tx, database.Value[string], "SELECT permission FROM runtime_permissions WHERE owner = ?", owner)
	if err != nil {
		return err
	}
	for index := range wanted {
		known := &wanted[index]
		if slices.Contains(previous, string(known.Permission)) {
			continue
		}
		for _, held := range slices.Concat(known.Replaces, known.Follows) {
			if err := GrantWhereHeld(ctx, tx, string(known.Permission), held); err != nil {
				return err
			}
		}
	}
	if err := forget(ctx, tx, owner, slices.DeleteFunc(slices.Clone(previous), func(permission string) bool {
		return slices.ContainsFunc(wanted, func(known Registration) bool { return string(known.Permission) == permission })
	})); err != nil {
		return err
	}
	for index := range wanted {
		if err := register(ctx, tx, owner, &wanted[index], active, !slices.Contains(previous, string(wanted[index].Permission))); err != nil {
			return err
		}
	}
	return nil
}

func forget(ctx context.Context, tx *database.Tx, owner string, lost []string) error {
	if len(lost) > 0 {
		if _, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM role_permissions WHERE permission IN ").AddList(lost)); err != nil {
			return err
		}
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM runtime_permissions WHERE owner = ?", owner)
	return err
}

func register(ctx context.Context, tx *database.Tx, owner string, wanted *Registration, active, added bool) error {
	var needs *string
	if len(wanted.Needs) > 0 {
		written, err := database.JSON(wanted.Needs)
		if err != nil {
			return err
		}
		needs = &written
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO runtime_permissions (permission, owner, is_active, label, description, area, needs) VALUES (?, ?, ?, ?, ?, ?, ?)",
		string(wanted.Permission), owner, active, wanted.Label, wanted.Description, wanted.Area, needs)
	if database.Duplicated(err) {
		return fault.Newf(fault.Conflict, "permission_already_registered", "the permission %s is already registered by another owner", wanted.Permission)
	}
	if err != nil || !added || len(wanted.Roles) == 0 {
		return err
	}
	_, err = database.Run(ctx, tx, database.NewStatement("INSERT IGNORE INTO role_permissions (role_id, permission, scope) SELECT id, ?, 'organization' FROM roles WHERE `key` IN ",
		string(wanted.Permission)).AddList(wanted.Roles))
	return err
}

func SetActive(ctx context.Context, tx *database.Tx, owner string, active bool) error {
	tx.AfterCommit(module.Changed)
	_, err := database.Exec(ctx, tx, "UPDATE runtime_permissions SET is_active = ? WHERE owner = ?", active, owner)
	return err
}

func Remove(ctx context.Context, tx *database.Tx, owner string) error {
	tx.AfterCommit(module.Changed)
	if _, err := database.Exec(ctx, tx, "DELETE rp FROM role_permissions rp JOIN runtime_permissions p ON p.permission = rp.permission WHERE p.owner = ?", owner); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM runtime_permissions WHERE owner = ?", owner)
	return err
}

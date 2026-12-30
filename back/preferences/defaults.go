package preferences

import (
	"context"
	"reflect"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/organization"
	"aphel/tenant"
)

const (
	eventKeybindings = "organization.keybindings_updated"
	eventInterface   = "organization.ui_plugin_updated"

	settingsObject  = "CASE WHEN settings IS NULL OR JSON_TYPE(settings) = 'NULL' THEN JSON_OBJECT() ELSE settings END"
	interfaceStored = "NULLIF(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(settings, '$.ui_plugin')), 'null'), '')"
)

func saveDefaultKeybindings(ctx context.Context, wanted Keybindings) (Keybindings, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	var problems fault.Problems
	tidied := wanted.tidy(&problems)
	if err := problems.Failure("invalid keybindings"); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return tidied, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		stored, err := database.First(ctx, tx, scanKeybindings, "SELECT JSON_EXTRACT(settings, '$.keybindings') FROM organization_settings WHERE id = 1 FOR UPDATE")
		if err != nil {
			return err
		}
		previous := Keybindings{}
		if stored != nil {
			previous = *stored
		}
		if reflect.DeepEqual(previous, tidied) {
			return nil
		}
		written, err := database.JSON(tidied)
		if err != nil {
			return err
		}
		if _, err := database.Exec(ctx, tx, "UPDATE organization_settings SET settings = JSON_SET("+settingsObject+", '$.keybindings', CAST(? AS JSON)) WHERE id = 1", written); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: organization.Ref(),
			Type:   eventKeybindings,
			Payload: struct {
				Keybindings Keybindings `json:"keybindings"`
				Previous    Keybindings `json:"previous"`
			}{tidied, previous},
		})
	})
}

func scanKeybindings(row database.Row) (Keybindings, error) {
	var stored database.Stored[any]
	err := row.Scan(&stored)
	return keybindingsIn(stored.Value), err
}

func saveDefaultInterface(ctx context.Context, wanted *string) error {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return err
	}
	if wanted != nil {
		var problems fault.Problems
		if err := checkInterface(ctx, *wanted, &problems); err != nil {
			return err
		}
		if err := problems.Failure("invalid interface plugin"); err != nil {
			return err
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		previous, err := lockInterface(ctx, tx)
		if err != nil || reflect.DeepEqual(previous, wanted) {
			return err
		}
		if err := writeInterface(ctx, tx, wanted); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: organization.Ref(),
			Type:   eventInterface,
			Payload: struct {
				Plugin   *string `json:"ui_plugin"`
				Previous *string `json:"previous"`
			}{wanted, previous},
		})
	})
}

func lockInterface(ctx context.Context, tx *database.Tx) (*string, error) {
	stored, err := database.First(ctx, tx, database.Value[*string], "SELECT "+interfaceStored+" FROM organization_settings WHERE id = 1 FOR UPDATE")
	if err != nil || stored == nil {
		return nil, err
	}
	return *stored, nil
}

func writeInterface(ctx context.Context, tx *database.Tx, plugin *string) error {
	if plugin == nil {
		_, err := database.Exec(ctx, tx, "UPDATE organization_settings SET settings = JSON_REMOVE(settings, '$.ui_plugin') WHERE id = 1 AND settings IS NOT NULL AND JSON_TYPE(settings) = 'OBJECT'")
		return err
	}
	_, err := database.Exec(ctx, tx, "UPDATE organization_settings SET settings = JSON_SET("+settingsObject+", '$.ui_plugin', ?) WHERE id = 1", *plugin)
	return err
}

func ForgetInterface(ctx context.Context, tx *database.Tx, plugin string) error {
	if _, err := database.Exec(ctx, tx, "UPDATE user_preferences SET ui_plugin = NULL WHERE ui_plugin = ?", plugin); err != nil {
		return err
	}
	chosen, err := lockInterface(ctx, tx)
	if err != nil || chosen == nil || *chosen != plugin {
		return err
	}
	return writeInterface(ctx, tx, nil)
}

func DefaultInterface(ctx context.Context, q database.Querier) (*string, error) {
	stored, err := database.First(ctx, q, database.Value[*string], "SELECT "+interfaceStored+" FROM organization_settings WHERE id = 1")
	if err != nil || stored == nil {
		return nil, err
	}
	return *stored, nil
}

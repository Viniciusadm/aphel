package store

import (
	"context"
	"time"

	"aphel/database"
)

type Pack struct {
	Key         string
	Name        string
	Version     string
	Description *string
	InstalledAt time.Time
	UpdatedAt   time.Time
}

func Packs(ctx context.Context, q database.Querier) ([]Pack, error) {
	return database.All(ctx, q, func(row database.Row) (found Pack, err error) {
		return found, row.Scan(&found.Key, &found.Name, &found.Version, &found.Description, &found.InstalledAt, &found.UpdatedAt)
	}, "SELECT pack_key, name, version, description, installed_at, updated_at FROM plugins_packs ORDER BY name")
}

func SavePack(ctx context.Context, tx *database.Tx, saved *Pack, declared any, installer *string) error {
	written, err := database.JSON(declared)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO plugins_packs (pack_key, name, version, description, manifest, installed_by) VALUES (?, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE name = VALUES(name), version = VALUES(version), description = VALUES(description), manifest = VALUES(manifest), "+
		"installed_by = VALUES(installed_by), updated_at = CURRENT_TIMESTAMP(6)", saved.Key, saved.Name, saved.Version, saved.Description, written, installer)
	return err
}

func SetPack(ctx context.Context, q database.Querier, plugin, pack string) error {
	_, err := database.Exec(ctx, q, "UPDATE plugins_installed SET pack_key = ? WHERE plugin_key = ?", pack, plugin)
	return err
}

type Resource struct {
	Kind       string
	ResourceID *string
	DataHash   string
	Applied    any
	Status     string
}

func PackResources(ctx context.Context, q database.Querier, pack string) (map[string]Resource, error) {
	found := map[string]Resource{}
	_, err := database.All(ctx, q, func(row database.Row) (key string, err error) {
		var resource Resource
		var applied database.Stored[any]
		err = row.Scan(&key, &resource.Kind, &resource.ResourceID, &resource.DataHash, &applied, &resource.Status)
		resource.Applied = applied.Value
		found[key] = resource
		return key, err
	}, "SELECT resource_key, kind, resource_id, data_hash, applied, status FROM plugins_pack_resources WHERE pack_key = ?", pack)
	return found, err
}

type SavedResource struct {
	Pack, Key, Kind string
	Target          *string
	ResourceID      *string
	Mode            string
	DataHash        string
	Applied         any
	Status          string
	Error           any
}

func SavePackResource(ctx context.Context, q database.Querier, saved *SavedResource) error {
	applied, err := optionalJSON(saved.Applied)
	if err != nil {
		return err
	}
	failure, err := optionalJSON(saved.Error)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, q, "INSERT INTO plugins_pack_resources (pack_key, resource_key, kind, target, resource_id, mode, data_hash, applied, status, error) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE kind = VALUES(kind), target = VALUES(target), "+
		"resource_id = COALESCE(VALUES(resource_id), resource_id), mode = VALUES(mode), "+
		"data_hash = IF(VALUES(status) = 'failed', data_hash, VALUES(data_hash)), applied = COALESCE(VALUES(applied), applied), "+
		"status = VALUES(status), error = VALUES(error), applied_at = CURRENT_TIMESTAMP(6)",
		saved.Pack, saved.Key, saved.Kind, saved.Target, saved.ResourceID, saved.Mode, saved.DataHash, applied, saved.Status, failure)
	return err
}

func optionalJSON(value any) (*string, error) {
	if value == nil {
		return nil, nil
	}
	written, err := database.JSON(value)
	return &written, err
}

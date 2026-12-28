package store

import (
	"context"
	"maps"
	"time"

	"aphel/database"
	"aphel/fault"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
)

const CodeInstallerMissing = "plugin_installer_missing"

type Installed struct {
	Key         string
	Name        string
	Version     string
	Description *string
	Manifest    *manifest.Manifest
	Checksum    string
	Enabled     bool
	Settings    map[string]any
	InstalledBy *string
	InstalledAt time.Time
	UpdatedAt   time.Time
	Pack        *string
}

func (i *Installed) EffectiveSettings() map[string]any {
	settings := i.Manifest.SettingDefaults()
	maps.Copy(settings, i.Settings)
	for index := range i.Manifest.Settings {
		if setting := &i.Manifest.Settings[index]; setting.Sensitive() {
			delete(settings, setting.Key)
		}
	}
	return settings
}

const selectInstalled = "SELECT plugin_key, name, version, description, manifest, checksum, enabled, settings, installed_by, installed_at, updated_at, pack_key FROM plugins_installed"

func scanInstalled(row database.Row) (Installed, error) {
	var found Installed
	var written []byte
	var settings database.Stored[map[string]any]
	err := row.Scan(&found.Key, &found.Name, &found.Version, &found.Description, &written, &found.Checksum, &found.Enabled, &settings,
		&found.InstalledBy, &found.InstalledAt, &found.UpdatedAt, &found.Pack)
	if err != nil {
		return found, err
	}
	found.Settings = settings.Value
	found.Manifest, err = manifest.Decode(written)
	return found, err
}

func List(ctx context.Context, q database.Querier) ([]Installed, error) {
	return database.All(ctx, q, scanInstalled, selectInstalled+" ORDER BY name")
}

func Find(ctx context.Context, q database.Querier, key string) (*Installed, error) {
	return database.First(ctx, q, scanInstalled, selectInstalled+" WHERE plugin_key = ?", key)
}

func Version(ctx context.Context, q database.Querier) (uint64, error) {
	found, err := database.First(ctx, q, database.Value[uint64], "SELECT version FROM plugins_state WHERE id = 1")
	if err != nil || found == nil {
		return 0, err
	}
	return *found, nil
}

func Bump(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO plugins_state (id, version) VALUES (1, 1) ON DUPLICATE KEY UPDATE version = version + 1")
	return err
}

func DefaultInstaller(ctx context.Context, q database.Querier) (string, error) {
	found, err := database.First(ctx, q, database.Value[string], "SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id "+
		"WHERE u.status = 'active' AND r.`key` = 'admin' ORDER BY u.joined_at, u.id LIMIT 1")
	if err != nil {
		return "", err
	}
	if found == nil {
		return "", fault.New(fault.Conflict, CodeInstallerMissing, "the organization has no active administrator to run the plugin on behalf of")
	}
	return *found, nil
}

func Save(ctx context.Context, tx *database.Tx, saved *bundle.Package, installer, pack *string) error {
	declared := saved.Manifest
	written, err := database.JSON(declared)
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "INSERT INTO plugins_installed (plugin_key, name, version, description, manifest, checksum, enabled, settings, installed_by, pack_key) "+
		"VALUES (?, ?, ?, ?, ?, ?, TRUE, JSON_OBJECT(), ?, ?) ON DUPLICATE KEY UPDATE name = VALUES(name), version = VALUES(version), "+
		"description = VALUES(description), manifest = VALUES(manifest), checksum = VALUES(checksum), installed_by = VALUES(installed_by), "+
		"pack_key = VALUES(pack_key), updated_at = CURRENT_TIMESTAMP(6)",
		declared.Key, declared.Name, declared.Version, declared.Description, written, saved.Checksum, installer, pack); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "DELETE FROM plugins_files WHERE plugin_key = ?", declared.Key); err != nil {
		return err
	}
	for _, file := range saved.Files {
		if _, err := database.Exec(ctx, tx, "INSERT INTO plugins_files (plugin_key, path, content_type, content) VALUES (?, ?, ?, ?)",
			declared.Key, file.Path, file.ContentType, file.Content); err != nil {
			return err
		}
	}
	return nil
}

func SetEnabled(ctx context.Context, tx *database.Tx, key string, enabled bool) error {
	_, err := database.Exec(ctx, tx, "UPDATE plugins_installed SET enabled = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE plugin_key = ?", enabled, key)
	return err
}

func SetSettings(ctx context.Context, tx *database.Tx, key string, settings map[string]any) error {
	written, err := database.JSON(settings)
	if err == nil {
		_, err = database.Exec(ctx, tx, "UPDATE plugins_installed SET settings = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE plugin_key = ?", written, key)
	}
	return err
}

func Delete(ctx context.Context, tx *database.Tx, key string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM plugins_installed WHERE plugin_key = ?", key)
	return err
}

func scanFile(row database.Row) (found bundle.File, err error) {
	return found, row.Scan(&found.Path, &found.ContentType, &found.Content)
}

func File(ctx context.Context, q database.Querier, key, path string) (*bundle.File, error) {
	return database.First(ctx, q, scanFile, "SELECT f.path, f.content_type, f.content FROM plugins_files f "+
		"JOIN plugins_installed p ON p.plugin_key = f.plugin_key WHERE f.plugin_key = ? AND f.path = ? AND p.enabled = TRUE", key, path)
}

func FilesUnder(ctx context.Context, q database.Querier, key, directory string) ([]bundle.File, error) {
	return database.All(ctx, q, scanFile, "SELECT path, content_type, content FROM plugins_files WHERE plugin_key = ? AND path LIKE ? ORDER BY path",
		key, directory+"/%")
}

func WithBackend(ctx context.Context, q database.Querier) ([]string, error) {
	return database.All(ctx, q, database.Value[string], "SELECT plugin_key FROM plugins_files WHERE path = 'backend.wasm'")
}

func Backend(ctx context.Context, q database.Querier, key string) ([]byte, error) {
	found, err := database.First(ctx, q, database.Value[[]byte], "SELECT content FROM plugins_files WHERE plugin_key = ? AND path = 'backend.wasm'", key)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

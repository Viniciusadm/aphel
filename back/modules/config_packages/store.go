package config_packages

import (
	"context"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenant"
)

const (
	mostVersions   = 500
	installColumns = "i.id, i.name, i.format_version, i.template_key, i.summary, i.installed_by, u.display_name, i.installed_at"
	installTables  = " FROM config_package_installs i LEFT JOIN users u ON u.id = i.installed_by"
	versionColumns = "v.id, v.package_id, v.version, v.name, v.install_id, v.origin, v.package_sha256, v.installed_by, u.display_name, v.installed_at"
	versionTables  = " FROM config_package_versions v LEFT JOIN users u ON u.id = v.installed_by"
	newestInstalls = " ORDER BY i.installed_at DESC, i.id DESC LIMIT ? OFFSET ?"
	newestVersions = " ORDER BY v.installed_at DESC, v.id DESC LIMIT ?"
)

func scanInstall(row database.Row, more ...any) (found configuration.Install, err error) {
	var summary database.Stored[map[string]any]
	err = row.Scan(append([]any{&found.ID, &found.Name, &found.FormatVersion, &found.TemplateKey, &summary, &found.InstalledBy, &found.InstalledByName, &found.InstalledAt}, more...)...)
	found.Summary = summary.Value
	return found, err
}

func listInstalls(ctx context.Context, page httpapi.Page) ([]configuration.Install, int, error) {
	if err := administer(ctx); err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM config_package_installs")
	if err != nil {
		return nil, 0, err
	}
	found, err := database.All(ctx, db, func(row database.Row) (configuration.Install, error) { return scanInstall(row) },
		"SELECT "+installColumns+installTables+newestInstalls, page.Size, page.Offset())
	return found, *total, err
}

func findInstall(ctx context.Context, written string) (*configuration.Install, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, nil
	}
	return database.First(ctx, db, func(row database.Row) (configuration.Install, error) {
		var content []byte
		found, err := scanInstall(row, &content)
		found.Package = content
		return found, err
	}, "SELECT "+installColumns+", i.package"+installTables+" WHERE i.id = ?", id)
}

func requireInstall(ctx context.Context, id string) (*configuration.Install, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	found, err := findInstall(ctx, id)
	if err == nil && found == nil {
		err = fault.New(fault.NotFound, "config_package_install_not_found", "installation was not found")
	}
	return found, err
}

func insertInstall(ctx context.Context, tx *database.Tx, install *configuration.Install) error {
	summary, err := database.JSON(install.Summary)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO config_package_installs (id, name, format_version, template_key, package, summary, installed_by, installed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		install.ID, install.Name, install.FormatVersion, install.TemplateKey, string(install.Package), summary, install.InstalledBy, install.InstalledAt)
	return err
}

func scanVersion(row database.Row, more ...any) (found configuration.InstalledVersion, err error) {
	return found, row.Scan(append([]any{&found.ID, &found.PackageID, &found.Version, &found.Name, &found.InstallID, &found.Origin, &found.Hash,
		&found.InstalledBy, &found.InstalledByName, &found.InstalledAt}, more...)...)
}

func listVersions(ctx context.Context) ([]configuration.InstalledVersion, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (configuration.InstalledVersion, error) { return scanVersion(row) },
		"SELECT "+versionColumns+versionTables+newestVersions, mostVersions)
}

func latestVersion(ctx context.Context, packageID string) (*configuration.InstalledVersion, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (configuration.InstalledVersion, error) {
		var content []byte
		found, err := scanVersion(row, &content)
		found.Package = content
		return found, err
	}, "SELECT "+versionColumns+", v.applied_package"+versionTables+" WHERE v.package_id = ?"+newestVersions, packageID, 1)
}

type versionItem struct {
	id         string
	section    string
	kind       string
	key        string
	hash       string
	resolution string
}

func keptItems(ctx context.Context, versionID string) (map[string]bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, database.Value[string],
		"SELECT item_id FROM config_package_version_items WHERE version_id = ? AND resolution = ?", versionID, resolutionKept)
	kept := make(map[string]bool, len(found))
	for _, id := range found {
		kept[id] = true
	}
	return kept, err
}

func insertVersion(ctx context.Context, tx *database.Tx, version *configuration.InstalledVersion, items []versionItem) error {
	if _, err := database.Exec(ctx, tx, "INSERT INTO config_package_versions (id, package_id, version, name, install_id, origin, package_sha256, applied_package, installed_by, installed_at) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", version.ID, version.PackageID, version.Version, version.Name, version.InstallID, version.Origin, version.Hash,
		string(version.Package), version.InstalledBy, version.InstalledAt); err != nil || len(items) == 0 {
		return err
	}
	s := database.NewStatement("INSERT INTO config_package_version_items (version_id, item_id, section, kind, item_key, package_hash, resolution) VALUES ")
	for index, item := range items {
		if index > 0 {
			s.Add(", ")
		}
		s.Add("(?, ?, ?, ?, ?, ?, ?)", version.ID, item.id, item.section, item.kind, item.key, item.hash, item.resolution)
	}
	_, err := database.Run(ctx, tx, s)
	return err
}

type itemKeys struct{}

func (itemKeys) Keys(ctx context.Context, kind string) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	keys := map[string]string{}
	_, err = database.All(ctx, db, func(row database.Row) (id string, err error) {
		var key string
		err = row.Scan(&id, &key)
		keys[id] = key
		return id, err
	}, "SELECT item_id, `key` FROM config_item_keys WHERE item_type = ?", kind)
	return keys, err
}

func (itemKeys) Assign(ctx context.Context, tx *database.Tx, kind, id, key string) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO config_item_keys (item_type, item_id, `key`) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE `key` = VALUES(`key`)", kind, id, key)
	return err
}

func (itemKeys) StableKey(ctx context.Context, kind, id string) (string, error) {
	return storedKey(ctx, "SELECT `key` FROM config_item_keys WHERE item_type = ? AND item_id = ?", kind, id)
}

func (itemKeys) ResolveKey(ctx context.Context, kind, key string) (string, error) {
	return storedKey(ctx, "SELECT item_id FROM config_item_keys WHERE item_type = ? AND `key` = ?", kind, key)
}

func storedKey(ctx context.Context, statement, kind, value string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	found, err := database.First(ctx, db, database.Value[string], statement, kind, value)
	if err != nil || found == nil {
		return "", err
	}
	return *found, nil
}

func organizationLocale(ctx context.Context) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	locale, err := database.First(ctx, db, database.Value[string], "SELECT locale FROM organization_settings WHERE id = 1")
	if err != nil || locale == nil {
		return defaultLocale, err
	}
	return *locale, nil
}

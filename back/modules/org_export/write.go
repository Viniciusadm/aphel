package org_export

import (
	"context"
	"io"
	"log/slog"
	"os"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/fields"
	"aphel/module"
	"aphel/organization"
	"aphel/record"
	"aphel/tenant"
	"aphel/version"
)

const (
	packageName   = "Configuração da exportação completa"
	packageLocale = "pt-BR"
)

type writing struct {
	*archive
	*schema
	counted summary
}

func write(ctx context.Context, id string, withFiles bool, path string) (*summary, error) {
	file, err := newArchive(path)
	if err != nil {
		return nil, err
	}
	defer file.close()
	known, err := loadSchema(ctx)
	if err != nil {
		return nil, err
	}
	w := &writing{archive: file, schema: known, counted: summary{Records: map[string]uint64{}, Datasets: map[string]uint64{}}}
	for _, step := range []func(context.Context) error{w.configuration, w.members, w.records, w.datasets} {
		if err := step(ctx); err != nil {
			return nil, err
		}
	}
	if err := w.files(ctx, withFiles); err != nil {
		return nil, err
	}
	owner, err := organizationProfile(ctx)
	if err != nil {
		return nil, err
	}
	enabled, err := enabledModules(ctx)
	if err != nil {
		return nil, err
	}
	if err := w.finish(manifest{
		Format: format, FormatVersion: formatVersion, AphelVersion: version.Current, ExportedAt: clock.ExactText(clock.Now()), ExportID: id,
		Organization: *owner, IncludeFiles: withFiles, Counts: w.counted, Modules: enabled, Entries: w.entries,
	}); err != nil {
		return nil, err
	}
	written, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	w.counted.ArchiveBytes = uint64(written.Size())
	return &w.counted, nil
}

func exportPackage(ctx context.Context) (*configuration.Package, error) {
	packages, enabled, err := module.Provider[configuration.Packages](ctx)
	if err != nil || !enabled {
		return nil, err
	}
	name := packageName
	return packages.Export(ctx, configuration.ExportRequest{Name: &name}, packageLocale)
}

func (w *writing) configuration(ctx context.Context) error {
	content, err := exportPackage(ctx)
	if err != nil {
		return err
	}
	if err := w.add(packageFile, "config_package", 1, content); err != nil {
		return err
	}
	keys, err := configKeys(ctx)
	if err != nil {
		return err
	}
	count := 0
	for _, items := range keys {
		count += len(items)
	}
	if err := w.add(keysFile, "config_keys", count, keys); err != nil {
		return err
	}
	for index := range configSources {
		source := &configSources[index]
		if err := w.start(source.path(), "config_items", string(source.kind)); err != nil {
			return err
		}
		if err := w.table(ctx, selection{table: source.table}); err != nil {
			return err
		}
		w.end()
	}
	return nil
}

func (w *writing) table(ctx context.Context, wanted selection) error {
	return w.schema.each(ctx, wanted, func(page []row) error {
		for _, line := range page {
			if err := w.line(line); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *writing) members(ctx context.Context) error {
	found, err := members(ctx)
	if err != nil {
		return err
	}
	if err := w.start(membersFile, "members", ""); err != nil {
		return err
	}
	for index := range found {
		if err := w.line(&found[index]); err != nil {
			return err
		}
	}
	w.counted.Members = w.end()
	return nil
}

func (w *writing) records(ctx context.Context) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	for _, entity := range inRestoreOrder(registry.All()) {
		if err := w.start(recordPath(entity.Type), recordsEntry, entity.Type); err != nil {
			return err
		}
		if err := w.schema.each(ctx, selection{table: entity.Table, partition: entity.Partition}, func(page []row) error {
			return w.page(ctx, entity, page)
		}); err != nil {
			return err
		}
		w.counted.Records[entity.Type] = w.end()
	}
	return nil
}

func (w *writing) page(ctx context.Context, entity *record.Entity, page []row) error {
	if len(page) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	set, err := fields.All(ctx, entity)
	if err != nil {
		return err
	}
	ids := make([]string, len(page))
	for index, line := range page {
		ids[index], _ = line["id"].(string)
	}
	values, err := set.Values(ctx, db, ids)
	if err != nil {
		return err
	}
	for index, line := range page {
		custom := map[string]any{}
		for key, value := range values[ids[index]] {
			if value != nil {
				custom[key] = value
			}
		}
		if err := w.line(map[string]any{"id": line["id"], "row": line, "custom_fields": custom}); err != nil {
			return err
		}
	}
	return nil
}

func (w *writing) datasets(ctx context.Context) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	kinds := []string{crm.Note}
	for _, entity := range registry.All() {
		kinds = append(kinds, entity.Type)
	}
	for index := range datasets {
		known := &datasets[index]
		if w.tables[known.table] == nil {
			continue
		}
		wanted := selection{table: known.table, partition: known.only}
		if known.table == eventsTable {
			wanted.recordTypes = kinds
		}
		if err := w.start(known.path(), datasetEntry, known.table); err != nil {
			return err
		}
		if err := w.table(ctx, wanted); err != nil {
			return err
		}
		w.counted.Datasets[known.table] = w.end()
	}
	return nil
}

func (w *writing) files(ctx context.Context, included bool) error {
	var found []row
	err := w.schema.each(ctx, selection{table: filesTable, attached: true}, func(page []row) error {
		for _, line := range page {
			key, _ := line["storage_key"].(string)
			delete(line, "storage_key")
			line["path"] = nil
			if id, _ := line["id"].(string); included && id != "" && key != "" {
				kept, err := w.blob(ctx, line, blobsFolder+id, key)
				if err != nil {
					return err
				}
				if kept {
					line["path"] = blobsFolder + id
				}
			}
			found = append(found, line)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := w.start(filesFile, "files", ""); err != nil {
		return err
	}
	for _, line := range found {
		if err := w.line(line); err != nil {
			return err
		}
	}
	w.counted.Files = w.end()
	return nil
}

func (w *writing) blob(ctx context.Context, line row, path, key string) (bool, error) {
	staged, discard, err := temporary("aphel-org-export-*.blob")
	if err != nil {
		return false, err
	}
	defer discard()
	size, sum, err := fetch(ctx, key, staged)
	expected, declared := line["checksum"].(string)
	if err != nil || declared && expected != sum {
		slog.WarnContext(ctx, "a file could not be read or does not match its checksum and was left out of the organization export", "file_id", line["id"], "error", err)
		w.counted.MissingFiles++
		return false, nil
	}
	if err := w.start(path, blobEntry, ""); err != nil {
		return false, err
	}
	content, err := os.Open(staged)
	if err != nil {
		return false, err
	}
	defer content.Close()
	if _, err := io.Copy(w.content, content); err != nil {
		return false, err
	}
	w.current.Count = 1
	w.end()
	w.counted.FileBytes += uint64(size)
	return true, nil
}

func fetch(ctx context.Context, key, path string) (size int64, sum string, err error) {
	kept, err := organization.Storage(ctx)
	if err != nil {
		return 0, "", err
	}
	content, err := kept.Open(ctx, key)
	if err != nil {
		return 0, "", err
	}
	defer content.Close()
	return keep(content, path)
}

func keep(content io.Reader, path string) (size int64, sum string, err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, privateFile)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	read := newDigest()
	size, err = io.Copy(io.MultiWriter(file, read), content)
	return size, read.text(), err
}

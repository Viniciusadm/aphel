package org_export

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/files"
	"aphel/organization"
	"aphel/record"
	"aphel/tenant"
)

func (r *restoring) write(ctx context.Context, entities []*record.Entity, sets []*dataset) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		for index := range configSources {
			if err := r.fallbacks(ctx, tx, &configSources[index]); err != nil {
				return err
			}
		}
		if err := r.restoreFiles(ctx, tx); err != nil {
			return err
		}
		if err := r.restoreSets(ctx, tx, sets, true); err != nil {
			return err
		}
		for _, entity := range entities {
			if err := r.restoreRecords(ctx, tx, entity); err != nil {
				return err
			}
		}
		if err := r.restoreSets(ctx, tx, sets, false); err != nil {
			return err
		}
		for index := range r.deferred {
			if err := r.deferred[index].link(ctx, tx); err != nil {
				return err
			}
		}
		return r.announce(ctx, tx)
	})
}

func (r *restoring) announce(ctx context.Context, tx *database.Tx) error {
	outcome := map[string]any{
		"source_organization": r.report.Source, "export_id": r.report.ExportID, "ids_preserved": r.report.Preserved, "records": r.report.Records,
		"datasets": r.report.Datasets, "files": r.report.Files, "unmapped_members": len(r.report.UnmappedMembers),
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: organization.Ref(), Type: eventRestored, Payload: outcome, Changes: []change.Field{{Field: "restore", New: outcome}},
	})
}

func (r *restoring) fallbacks(ctx context.Context, tx *database.Tx, source *configSource) error {
	table, err := r.require(source.table)
	if err != nil {
		return err
	}
	if r.config[source.kind] == nil {
		r.config[source.kind] = map[string]string{}
	}
	known, used := r.config[source.kind], map[string]bool{}
	for _, id := range known {
		used[id] = true
	}
	return r.rows(source.path(), func(line row) error {
		old, _ := line["id"].(string)
		if _, mapped := known[old]; mapped || old == "" {
			return nil
		}
		id := old
		taken, err := table.taken(ctx, tx, []string{old})
		if err != nil {
			return err
		}
		if used[old] || taken > 0 {
			id = clock.NewID()
		}
		mapped := r.row(table, line)
		if mapped == nil {
			return nil
		}
		if mapped["id"] = id; source.kind == pipeline {
			mapped["is_default"] = false
		}
		if err := table.insert(ctx, tx, mapped, false); err != nil {
			return err
		}
		known[old], r.moved[old], r.settled[old] = id, id, true
		r.report.Fallbacks++
		return nil
	})
}

func (r *restoring) restoreFiles(ctx context.Context, tx *database.Tx) error {
	table, err := r.require(filesTable)
	if err != nil {
		return err
	}
	return r.rows(filesFile, func(line row) error {
		id, _ := line["id"].(string)
		path, _ := line["path"].(string)
		if id == "" {
			return nil
		}
		if r.reader.files[path] == nil {
			r.report.warn("files: binary content missing from the archive, attachments to it were not restored")
			r.report.Skipped[filesTable]++
			return nil
		}
		key := files.StorageKey(id, clock.Now())
		size, err := r.restoreBlob(ctx, line, id, path, key)
		if err != nil {
			return err
		}
		mapped := r.row(table, line)
		mapped["storage_key"] = key
		r.report.Files++
		r.report.FileBytes += uint64(size)
		return table.insert(ctx, tx, mapped, false)
	})
}

func (r *restoring) restoreBlob(ctx context.Context, line row, id, path, key string) (int64, error) {
	staged, discard, err := temporary("aphel-org-restore-*.blob")
	if err != nil {
		return 0, err
	}
	defer discard()
	content, err := r.open(path)
	if err != nil {
		return 0, err
	}
	defer content.Close()
	size, sum, err := keep(content, staged)
	if err != nil {
		return 0, unreadable(path, err)
	}
	if expected, declared := line["checksum"].(string); declared && expected != sum {
		return 0, refused("file %s does not match its checksum", id)
	}
	storage, err := organization.Storage(ctx)
	if err != nil {
		return 0, err
	}
	file, err := os.Open(staged)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	r.storageKeys = append(r.storageKeys, key)
	return size, storage.Put(ctx, key, file, size)
}

func (r *restoring) discard(ctx context.Context) {
	storage, err := organization.Storage(ctx)
	if err != nil {
		slog.WarnContext(ctx, "failed to remove the restored files after an aborted restore", "error", err)
		return
	}
	for _, key := range r.storageKeys {
		if err := storage.Delete(ctx, key); err != nil {
			slog.WarnContext(ctx, "failed to remove a restored file after an aborted restore", "error", err)
		}
	}
}

func (r *restoring) postpone(table *shape, line row) {
	id, _ := line["id"].(string)
	if id == "" {
		return
	}
	for _, name := range table.references {
		value, written := line[name].(string)
		if known := table.column(name); known == nil || !known.nullable || !written {
			continue
		}
		line[name] = nil
		r.deferred = append(r.deferred, deferred{table.name, name, id, value})
	}
}

func (r *restoring) restoreRecords(ctx context.Context, tx *database.Tx, entity *record.Entity) error {
	table, err := r.require(entity.Table)
	if err != nil {
		return err
	}
	set, err := fields.All(ctx, entity)
	if err != nil {
		return err
	}
	count := uint64(0)
	err = r.rows(recordPath(entity.Type), func(line row) error {
		content, _ := line["row"].(map[string]any)
		if content == nil {
			return nil
		}
		mapped := r.row(table, content)
		if mapped == nil {
			return nil
		}
		if entity.Partition != nil {
			mapped[entity.Partition.Column] = entity.Partition.Value
		}
		id, _ := mapped["id"].(string)
		if id == "" {
			r.report.Skipped[table.name]++
			return nil
		}
		original, _ := content["id"].(string)
		if !r.settled[original] {
			r.postpone(table, mapped)
			if err := table.insert(ctx, tx, mapped, r.moved[original] != ""); err != nil {
				return err
			}
		}
		count++
		custom, _ := line["custom_fields"].(map[string]any)
		return r.restoreCustom(ctx, tx, set, id, custom)
	})
	r.report.Records[entity.Type] = count
	return err
}

func written(value any) any {
	if number, numeric := value.(json.Number); numeric {
		return number.String()
	}
	return value
}

func (r *restoring) restoreCustom(ctx context.Context, tx *database.Tx, set *fields.Set, id string, custom map[string]any) error {
	values := map[*field.Definition]any{}
	for key, value := range custom {
		if value == nil {
			continue
		}
		known := set.Find(key)
		if known == nil || !known.Custom() {
			r.report.warn("%s.custom_fields.%s: field does not exist in the destination", set.Entity.Type, key)
			continue
		}
		if known.Definition.Type == field.User {
			user, mapped := r.user(value)
			if !mapped {
				continue
			}
			value = user
		}
		parsed, err := known.Definition.Parse(written(value))
		if err != nil {
			r.report.warn("%s.custom_fields.%s: %s", set.Entity.Type, key, err)
			continue
		}
		if parsed != nil {
			values[known.Definition] = parsed
		}
	}
	if len(values) == 0 {
		return nil
	}
	r.report.CustomValues += uint64(len(values))
	return fields.SaveParsed(ctx, tx, change.Ref{Type: set.Entity.Type, ID: id}, values)
}

func (r *restoring) restoreSets(ctx context.Context, tx *database.Tx, sets []*dataset, early bool) error {
	for _, known := range sets {
		if known.early != early {
			continue
		}
		table, err := r.require(known.table)
		if err != nil {
			return err
		}
		count := uint64(0)
		if err := r.rows(known.path(), func(line row) error {
			mapped := r.prepare(known, table, line)
			if mapped == nil {
				return nil
			}
			count++
			original, _ := line["id"].(string)
			return table.insert(ctx, tx, mapped, known.updates || r.moved[original] != "" || table.column("id") == nil)
		}); err != nil {
			return err
		}
		r.report.Datasets[known.table] = count
	}
	return nil
}

func (r *restoring) prepare(known *dataset, table *shape, line row) row {
	if known.leavesOut(line) {
		r.report.Skipped[table.name]++
		return nil
	}
	mapped := r.row(table, line)
	if mapped == nil {
		return nil
	}
	if known.table == templatesTable {
		owner, found := r.user(line["owner_id"])
		if !found {
			r.report.Skipped[table.name]++
			return nil
		}
		mapped["owner_key"] = owner
	}
	if known.table == sharesTable && line["grantee_type"] == "user" {
		user, found := r.user(line["grantee_id"])
		if !found {
			r.report.Skipped[table.name]++
			return nil
		}
		mapped["grantee_id"] = user
	}
	r.postpone(table, mapped)
	switch now := clock.ExactText(clock.Now()); known.table {
	case webhooksTable:
		mapped["is_active"], mapped["disabled_reason"], mapped["disabled_at"] = false, "manual", now
	case eventsTable:
		mapped["actor_id"] = nil
		if user, found := r.user(line["actor_id"]); found && line["actor_type"] == "user" {
			mapped["actor_id"] = user
		} else {
			mapped["actor_type"] = "system"
		}
		if mapped["dispatched_at"] == nil {
			mapped["dispatched_at"] = now
		}
	}
	return mapped
}

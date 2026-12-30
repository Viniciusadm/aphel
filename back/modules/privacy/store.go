package privacy

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/files"
	"aphel/httpapi"
	"aphel/module"
	"aphel/organization"
	"aphel/records"
	"aphel/redaction"
	"aphel/table"
	"aphel/tenant"
)

var requests = table.New[stored]("privacy_requests")

func existingTables(ctx context.Context, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	return database.Select(ctx, db, database.Value[string],
		database.NewStatement("SELECT TABLE_NAME FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME IN ").AddList(names))
}

func attachmentsOf(ctx context.Context, subjects []change.Ref) ([]shownAttachment, error) {
	if len(subjects) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement("SELECT a.id, a.file_id, a.record_type, a.record_id, a.created_at, f.storage_key, f.original_name, f.mime_type, f.size FROM attachments a JOIN files f ON f.id = a.file_id WHERE ")
	redaction.AddRefs(s, "a.record_type", "a.record_id", subjects)
	return database.Select(ctx, db, func(row database.Row) (found shownAttachment, err error) {
		return found, row.Scan(&found.ID, &found.FileID, &found.Record.RecordType, &found.Record.ID, &found.CreatedAt, &found.storageKey, &found.FileName, &found.Type, &found.Size)
	}, s.Add(" ORDER BY a.created_at"))
}

func find(ctx context.Context, id string) (*stored, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return requests.Find(ctx, db, id)
}

func (t *targets) keepExisting(ctx context.Context) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	var kept []change.Ref
	for start := 0; start < len(t.records); {
		end, kind := start, t.records[start].Type
		var ids []string
		for ; end < len(t.records) && t.records[end].Type == kind; end++ {
			ids = append(ids, t.records[end].ID)
		}
		start = end
		entity := registry.Find(kind)
		if !personal(entity) {
			continue
		}
		existing, err := records.Existing(ctx, db, entity, ids)
		if err != nil {
			return err
		}
		for _, id := range existing {
			kept = append(kept, change.Ref{Type: kind, ID: id})
		}
	}
	t.records = kept
	return nil
}

func listRequests(ctx context.Context, wanted status, page httpapi.Page) ([]*shownRequest, int, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	filter := database.NewStatement("WHERE TRUE")
	if wanted != "" {
		filter.Add(" AND status = ?", wanted)
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM privacy_requests ").Append(filter))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := requests.Where(ctx, db, filter.Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	shown := make([]*shownRequest, len(found))
	for index := range found {
		shown[index] = found[index].shown()
	}
	return shown, *total, err
}

func (s *stored) save(ctx context.Context, tx *database.Tx, from status) (bool, error) {
	var result any
	if s.Result != nil {
		written, err := database.JSON(s.Result)
		if err != nil {
			return false, err
		}
		result = written
	}
	count, err := database.Exec(ctx, tx, "UPDATE privacy_requests SET status = ?, executed_by = ?, result = ?, failure_reason = ?, file_id = ?, updated_at = ?, started_at = ?, finished_at = ? WHERE id = ? AND status = ?",
		s.Status, s.ExecutedBy, result, s.FailureReason, s.FileID, s.UpdatedAt, s.StartedAt, s.FinishedAt, s.ID, from)
	return count > 0, err
}

func (s *stored) claim(ctx context.Context, tx *database.Tx, subject change.Ref) (bool, error) {
	count, err := database.Exec(ctx, tx, "INSERT IGNORE INTO privacy_request_items (request_id, record_type, record_id) VALUES (?, ?, ?)", s.ID, subject.Type, subject.ID)
	return count > 0, err
}

func finishedExports(ctx context.Context, before time.Time) ([]stored, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return requests.Select(ctx, db, "WHERE kind = 'export' AND file_id IS NOT NULL AND finished_at < ? ORDER BY finished_at LIMIT ?", before, recordsAtOnce)
}

type written struct {
	id      string
	content []byte
}

func redactHistory(ctx context.Context, tx *database.Tx, subject change.Ref, wanted *redaction.Redaction) (total int, err error) {
	places := [][2]string{{"audit_logs", "changes"}, {"domain_events", "payload"}}
	for _, place := range places {
		if wanted.Empty() {
			break
		}
		rows, err := database.All(ctx, tx, func(row database.Row) (found written, err error) {
			return found, row.Scan(&found.id, &found.content)
		}, "SELECT id, "+place[1]+" FROM "+place[0]+" WHERE record_type = ? AND record_id = ? FOR UPDATE", subject.Type, subject.ID)
		if err != nil {
			return total, err
		}
		for _, row := range rows {
			var content any
			if err := json.Unmarshal(row.content, &content); err != nil {
				return total, err
			}
			redacted, changed := wanted.Apply(content)
			if !changed {
				continue
			}
			encoded, err := database.JSON(redacted)
			if err != nil {
				return total, err
			}
			if _, err := database.Exec(ctx, tx, "UPDATE "+place[0]+" SET "+place[1]+" = ? WHERE id = ?", encoded, row.id); err != nil {
				return total, err
			}
			total++
		}
	}
	for _, place := range [][2]string{places[1], places[0]} {
		count, err := wanted.Rewrite(ctx, tx, place[0], place[1])
		if err != nil {
			return total, err
		}
		total += count
	}
	return total, nil
}

func attachedFiles(ctx context.Context, tx *database.Tx, subject change.Ref) ([]string, error) {
	return database.All(ctx, tx, database.Value[string], "SELECT file_id FROM attachments WHERE record_type = ? AND record_id = ? FOR UPDATE", subject.Type, subject.ID)
}

func scanFile(row database.Row) (*files.File, error) {
	found := &files.File{}
	return found, row.Scan(&found.ID, &found.StorageKey)
}

func detachAll(ctx context.Context, tx *database.Tx, subject change.Ref) (int, []*files.File, error) {
	attached, err := attachedFiles(ctx, tx, subject)
	if err != nil || len(attached) == 0 {
		return 0, nil, err
	}
	if _, err := database.Exec(ctx, tx, "DELETE FROM attachments WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID); err != nil {
		return 0, nil, err
	}
	references, err := files.ExistingReferences(ctx, tx)
	if err != nil {
		return 0, nil, err
	}
	orphans, err := database.Select(ctx, tx, scanFile,
		database.NewStatement("SELECT f.id, f.storage_key FROM files f WHERE f.id IN ").AddList(attached).Add(" AND "+files.Unreferenced(references, "f")))
	if err != nil {
		return 0, nil, err
	}
	return len(attached), orphans, deleteFiles(ctx, tx, orphans)
}

func goneFiles(ctx context.Context, tx *database.Tx, attached []string) (int, error) {
	if len(attached) == 0 {
		return 0, nil
	}
	attached = slices.Compact(slices.Sorted(slices.Values(attached)))
	left, err := database.SelectFirst(ctx, tx, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM files WHERE id IN ").AddList(attached))
	if err != nil {
		return 0, err
	}
	return len(attached) - *left, nil
}

func deleteFiles(ctx context.Context, tx *database.Tx, gone []*files.File) error {
	if len(gone) == 0 {
		return nil
	}
	ids := make([]string, len(gone))
	for index, file := range gone {
		ids[index] = file.ID
	}
	_, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM files WHERE id IN ").AddList(ids))
	return err
}

func removeFiles(ctx context.Context, gone []*files.File) (int, error) {
	keys := make([]string, len(gone))
	for index, file := range gone {
		keys[index] = file.StorageKey
	}
	return removeStored(ctx, keys)
}

func removeStored(ctx context.Context, keys []string) (removed int, err error) {
	if len(keys) == 0 {
		return 0, nil
	}
	kept, err := organization.Storage(ctx)
	if err != nil {
		return 0, err
	}
	for _, key := range keys {
		if err := kept.Delete(ctx, key); err != nil {
			slog.WarnContext(ctx, "could not remove a stored file", "key", key, "error", err)
			continue
		}
		removed++
	}
	return removed, nil
}

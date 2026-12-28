package imports

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/privacy"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/files"
	"aphel/payload"
	"aphel/redaction"
	"aphel/tenant"
)

const (
	joined = " FROM import_rows r JOIN import_jobs j ON j.id = r.import_job_id WHERE "

	manageData access.Permission = "privacy.manage"
)

type place struct {
	job string
	row int
}

func (p place) id() string { return p.job + ":" + strconv.Itoa(p.row) }

func placesIn(ids []string) ([]place, error) {
	found := make([]place, len(ids))
	for index, id := range ids {
		written, number, _ := strings.Cut(id, ":")
		job, valid := clock.ParseID(written)
		row, err := strconv.ParseUint(number, 10, 32)
		if !valid || err != nil {
			return nil, fault.New(fault.Validation, "", "invalid import privacy target")
		}
		found[index] = place{job, int(row)}
	}
	return found, nil
}

func selected(s *database.Statement, records []change.Ref, places []place) {
	s.Add("(FALSE")
	for _, known := range places {
		s.Add(" OR (r.import_job_id = ? AND r.row_index = ?)", known.job, known.row)
	}
	if len(records) > 0 {
		s.Add(" OR ")
		redaction.AddRefs(s, "j.record_type", "r.record_id", records)
	}
	s.Add(")")
}

func onRows[T any](ctx context.Context, scan func(database.Row) (T, error), s *database.Statement) ([]T, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, scan, s)
}

var personal = &privacy.Source{
	Key: "imports", Labels: field.Localized("Import rows", "Linhas de importação"),
	Available: func(ctx context.Context) (bool, error) {
		db, err := tenant.DB(ctx)
		if err != nil {
			return false, err
		}
		return redaction.TableExists(ctx, db, "import_rows")
	},
	Search: func(ctx context.Context, subject *redaction.Subject, _ []change.Ref, limit int) ([]privacy.Item, error) {
		if err := access.Require(ctx, manageData); err != nil {
			return nil, err
		}
		s := database.NewStatement("SELECT r.import_job_id, r.row_index, r.record_id, r.status, j.record_type, j.file_name, j.created_at" + joined)
		subject.AddMatch(s, "CONCAT_WS(' ', CAST(r.raw AS CHAR),j.file_name,CAST(j.headers AS CHAR),CAST(r.errors AS CHAR))")
		return onRows(ctx, func(row database.Row) (found privacy.Item, err error) {
			var at place
			var id *string
			var status, kind, file string
			var created clock.Moment
			if err := row.Scan(&at.job, &at.row, &id, &status, &kind, &file, &created); err != nil {
				return found, err
			}
			found = privacy.Item{
				Target: privacy.Target{Source: "imports", ID: at.id()}, Title: fmt.Sprintf("%s:%d", file, at.row), Reason: "mention",
				Metadata: map[string]any{"status": status, "created_at": clock.Instant{Time: created.Time}},
			}
			if id != nil {
				found.Record = &change.Ref{Type: kind, ID: *id}
			}
			return found, nil
		}, s.Add(" ORDER BY j.created_at DESC, r.import_job_id, r.row_index LIMIT ?", limit))
	},
	Existing: func(ctx context.Context, ids []string) ([]string, error) {
		if err := access.Require(ctx, manageData); err != nil {
			return nil, err
		}
		places, err := placesIn(ids)
		if err != nil || len(places) == 0 {
			return nil, err
		}
		s := database.NewStatement("SELECT r.import_job_id, r.row_index" + joined)
		selected(s, nil, places)
		return onRows(ctx, func(row database.Row) (string, error) {
			var at place
			err := row.Scan(&at.job, &at.row)
			return at.id(), err
		}, s)
	},
	Snapshot: snapshot, Erase: erase,
}

func snapshot(ctx context.Context, records []change.Ref, ids []string) (*privacy.Snapshot, error) {
	if err := access.Require(ctx, manageData); err != nil {
		return nil, err
	}
	places, err := placesIn(ids)
	taken := &privacy.Snapshot{}
	if err != nil || len(records)+len(places) == 0 {
		return taken, err
	}
	s := database.NewStatement("SELECT r.import_job_id, r.row_index, r.record_id, r.status, r.raw, r.errors, j.record_type" + joined)
	selected(s, records, places)
	_, err = onRows(ctx, func(row database.Row) (none struct{}, err error) {
		var at place
		var record *string
		var status, kind string
		var written, problems []byte
		if err := row.Scan(&at.job, &at.row, &record, &status, &written, &problems, &kind); err != nil {
			return none, err
		}
		var raw, errors any
		if err := payload.Decode(written, &raw); err != nil {
			return none, err
		}
		if problems != nil {
			if err := payload.Decode(problems, &errors); err != nil {
				return none, err
			}
		}
		taken.Identifiers = append(taken.Identifiers, raw)
		taken.Data = append(taken.Data, map[string]any{
			"import_job_id": at.job, "row_index": at.row, "status": status, "record_type": kind, "record_id": record, "raw": raw, "errors": errors,
		})
		return none, nil
	}, s.Add(" ORDER BY r.import_job_id, r.row_index"))
	return taken, err
}

type affectedRow struct {
	place
	record *string
	kind   string
}

func erase(ctx context.Context, tx *database.Tx, request *privacy.Request) (erased privacy.Erased, err error) {
	if err := access.Require(ctx, manageData); err != nil {
		return erased, err
	}
	places, err := placesIn(request.Items)
	if err != nil {
		return erased, err
	}
	mentions := request.Redaction.Mentions()
	if len(request.Records)+len(places) == 0 && mentions.Empty() {
		return erased, nil
	}
	s := database.NewStatement("SELECT r.import_job_id, r.row_index, r.record_id, j.record_type" + joined + "(")
	selected(s, request.Records, places)
	for _, term := range mentions.Values() {
		s.Add(" OR LOWER(CONCAT_WS(' ',CAST(r.raw AS CHAR),CAST(r.errors AS CHAR),j.file_name,CAST(j.headers AS CHAR),CAST(j.preview AS CHAR))) LIKE ? ESCAPE '!'", database.Containing(term))
	}
	rows, err := database.Select(ctx, tx, func(row database.Row) (found affectedRow, err error) {
		return found, row.Scan(&found.job, &found.row, &found.record, &found.kind)
	}, s.Add(") ORDER BY r.import_job_id,r.row_index"))
	if err != nil {
		return erased, err
	}
	jobs := map[string]bool{}
	for _, row := range rows {
		jobs[row.job] = true
	}
	var kept []string
	for _, id := range slices.Sorted(maps.Keys(jobs)) {
		released, err := redactJob(ctx, tx, id, clock.Moment{Time: request.At})
		if err != nil {
			return erased, err
		}
		kept = append(kept, released...)
	}
	for index := range rows {
		row := &rows[index]
		whole := slices.Contains(places, row.place) || row.record != nil && slices.Contains(request.Records, change.Ref{Type: row.kind, ID: *row.record})
		changed, err := row.redact(ctx, tx, whole, mentions)
		if err != nil {
			return erased, err
		}
		if changed {
			erased.Affected++
		}
	}
	for _, id := range slices.Sorted(maps.Keys(jobs)) {
		totals, err := totalsOf(ctx, tx, id)
		if err != nil {
			return erased, err
		}
		written, err := payload.Encode(totals)
		if err != nil {
			return erased, err
		}
		if _, err := database.Exec(ctx, tx, "UPDATE import_jobs SET totals = ? WHERE id = ?", string(written), id); err != nil {
			return erased, err
		}
	}
	return erased, files.DeleteUnreferenced(ctx, tx, slices.Compact(slices.Sorted(slices.Values(kept))))
}

func redactJob(ctx context.Context, tx *database.Tx, id string, at clock.Moment) ([]string, error) {
	var current status
	var file, report *string
	var written []byte
	found, err := database.First(ctx, tx, func(row database.Row) (none struct{}, err error) {
		return none, row.Scan(&current, &file, &report, &written)
	}, "SELECT status, file_id, error_file_id, headers FROM import_jobs WHERE id = ? FOR UPDATE", id)
	if err != nil || found == nil {
		return nil, err
	}
	if current == queued || current == running {
		return nil, fault.New(fault.Conflict, "privacy_import_busy", "an affected import is still queued or running")
	}
	var headers []string
	if err := json.Unmarshal(written, &headers); err != nil {
		return nil, err
	}
	for index := range headers {
		headers[index] = strconv.Itoa(index + 1)
	}
	if written, err = payload.Encode(headers); err != nil {
		return nil, err
	}
	var kept []string
	for _, one := range []*string{file, report} {
		if one != nil {
			kept = append(kept, *one)
		}
	}
	_, err = database.Exec(ctx, tx, "UPDATE import_jobs SET file_id = NULL, error_file_id = NULL, file_name = 'redacted-import.csv', preview = JSON_ARRAY(), headers = ?, "+
		"privacy_redacted_at = ?, updated_at = ?, failure_reason = 'privacy_redacted', status = IF(status = 'draft','failed',status), finished_at = COALESCE(finished_at,?) WHERE id = ?",
		string(written), at, at, at, id)
	return kept, err
}

func (r *affectedRow) redact(ctx context.Context, tx *database.Tx, whole bool, mentions *redaction.Redaction) (bool, error) {
	if whole {
		_, err := database.Exec(ctx, tx, "UPDATE import_rows SET raw = JSON_ARRAY(), errors = NULL, record_id = NULL, status = 'skipped', action = NULL WHERE import_job_id = ? AND row_index = ?", r.job, r.row)
		return true, err
	}
	var written [2]*string
	found, err := database.First(ctx, tx, func(row database.Row) (none struct{}, err error) { return none, row.Scan(&written[0], &written[1]) },
		"SELECT raw, errors FROM import_rows WHERE import_job_id = ? AND row_index = ? FOR UPDATE", r.job, r.row)
	if err != nil || found == nil {
		return false, err
	}
	changed := false
	for index, content := range written {
		if content == nil {
			continue
		}
		var value any
		if err := payload.Decode([]byte(*content), &value); err != nil {
			return false, err
		}
		redacted, touched := mentions.Apply(value)
		if !touched {
			continue
		}
		encoded, err := payload.Encode(redacted)
		if err != nil {
			return false, err
		}
		kept := string(encoded)
		written[index], changed = &kept, true
	}
	if !changed {
		return false, nil
	}
	_, err = database.Exec(ctx, tx, "UPDATE import_rows SET raw = ?, errors = ? WHERE import_job_id = ? AND row_index = ?", written[0], written[1], r.job, r.row)
	return true, err
}

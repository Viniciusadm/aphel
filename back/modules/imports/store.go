package imports

import (
	"context"
	"encoding/json"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/imports"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/table"
	"aphel/tenant"
)

var jobsTable = table.New[job]("import_jobs")

const rowsInserted = 500

type rowStatus string

const (
	rowPending  rowStatus = "pending"
	rowImported rowStatus = "imported"
	rowSkipped  rowStatus = "skipped"
	rowFailed   rowStatus = "failed"

	created = "created"
	updated = "updated"
)

type row struct {
	Index    int        `json:"row_index"`
	Status   rowStatus  `json:"status"`
	Action   *string    `json:"action"`
	RecordID *string    `json:"record_id"`
	Errors   []rowError `json:"errors"`
	Cells    []string   `json:"cells"`
}

func scanRow(from database.Row) (found row, err error) {
	var problems, cells []byte
	if err := from.Scan(&found.Index, &found.Status, &found.Action, &found.RecordID, &problems, &cells); err != nil {
		return found, err
	}
	found.Errors, found.Cells = []rowError{}, []string{}
	if problems != nil {
		if err := json.Unmarshal(problems, &found.Errors); err != nil {
			return found, err
		}
	}
	return found, json.Unmarshal(cells, &found.Cells)
}

const selectRows = "SELECT row_index, status, action, record_id, errors, raw FROM import_rows WHERE import_job_id = ?"

func findJob(ctx context.Context, id string) (*job, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return jobsTable.Find(ctx, db, id)
}

func listJobs(ctx context.Context, kind string, page httpapi.Page) ([]imports.Job, int, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	filtered := func(s *database.Statement) *database.Statement {
		if !scope.Has(access.SettingsManage) {
			s.Add(" AND created_by = ?", scope.UserID)
		}
		if kind != "" {
			s.Add(" AND record_type = ?", kind)
		}
		return s
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], filtered(database.NewStatement("SELECT COUNT(*) FROM import_jobs WHERE TRUE")))
	if err != nil || *total == 0 {
		return nil, 0, err
	}
	found, err := jobsTable.Where(ctx, db, filtered(database.NewStatement("WHERE TRUE")).Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	shown := make([]imports.Job, len(found))
	for index := range found {
		shown[index] = *found[index].view(nil, nil)
	}
	return shown, *total, err
}

func (j *job) insert(ctx context.Context, file *files.File) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := files.Register(ctx, tx, file); err != nil {
			return err
		}
		return jobsTable.Insert(ctx, tx, j)
	})
}

func (j *job) save(ctx context.Context, tx *database.Tx) error {
	redacted, err := database.First(ctx, tx, database.Value[bool], "SELECT privacy_redacted_at IS NOT NULL FROM import_jobs WHERE id = ? FOR UPDATE", j.ID)
	switch {
	case err != nil:
		return err
	case redacted == nil:
		return missing()
	case *redacted:
		return fault.New(fault.Conflict, codeNotRetryable, "privacy-redacted imports cannot be changed or retried")
	}
	return jobsTable.Update(ctx, tx, j)
}

func saveJob(ctx context.Context, known *job) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return known.save(ctx, tx) })
}

func (j *job) finish(ctx context.Context, report *files.File, noted change.Mutation) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	ctx, noted.Record = change.By(ctx, change.Actor{Kind: "system"}), j.ref()
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if report != nil {
			if err := files.Register(ctx, tx, report); err != nil {
				return err
			}
		}
		if err := j.save(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, noted)
	})
}

func (j *job) remove(ctx context.Context, fileIDs []string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := jobsTable.Delete(ctx, tx, j); err != nil {
			return err
		}
		if len(fileIDs) > 0 {
			if _, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM files WHERE id IN ").AddList(fileIDs)); err != nil {
				return err
			}
		}
		return change.Audit(ctx, tx, change.Mutation{Record: j.ref(), Type: eventDeleted, Changes: []change.Field{{Field: "import", Old: j.ID}}})
	})
}

func storedFiles(ctx context.Context, ids []string) ([]*files.File, error) {
	var found []*files.File
	for _, id := range ids {
		file, err := files.Find(ctx, id)
		if err != nil {
			return nil, err
		}
		if file != nil {
			found = append(found, file)
		}
	}
	return found, nil
}

func insertRows(ctx context.Context, tx *database.Tx, id string, rows []imports.Row) error {
	for start := 0; start < len(rows); start += rowsInserted {
		s := database.NewStatement("INSERT INTO import_rows (import_job_id, row_index, status, raw) VALUES ")
		for index, one := range rows[start:min(start+rowsInserted, len(rows))] {
			if index > 0 {
				s.Add(", ")
			}
			raw, err := payload.Encode(one.Cells)
			if err != nil {
				return err
			}
			s.Add("(?, ?, ?, ?)", id, one.Index, rowPending, string(raw))
		}
		if _, err := database.Run(ctx, tx, s); err != nil {
			return err
		}
	}
	return nil
}

func pendingRows(ctx context.Context, id string) ([]row, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scanRow, selectRows+" AND status = 'pending' ORDER BY row_index LIMIT ?", id, rowsAtOnce)
}

func failedRows(ctx context.Context, id string) ([]row, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scanRow, selectRows+" AND status = 'failed' ORDER BY row_index", id)
}

func listRows(ctx context.Context, id string, wanted rowStatus, page httpapi.Page) ([]row, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	filtered := func(s *database.Statement) *database.Statement {
		if wanted != "" {
			s.Add(" AND status = ?", wanted)
		}
		return s
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], filtered(database.NewStatement("SELECT COUNT(*) FROM import_rows WHERE import_job_id = ?", id)))
	if err != nil || *total == 0 {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, scanRow, filtered(database.NewStatement(selectRows, id)).Add(" ORDER BY row_index LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

type outcome struct {
	index  int
	status rowStatus
	action string
	record string
	errors []rowError
}

func filled(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func (o *outcome) store(ctx context.Context, id string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	var problems any
	if len(o.errors) > 0 {
		written, err := payload.Encode(o.errors)
		if err != nil {
			return err
		}
		problems = string(written)
	}
	_, err = database.Exec(ctx, db, "UPDATE import_rows SET status = ?, action = ?, record_id = ?, errors = ?, processed_at = CURRENT_TIMESTAMP(6) WHERE import_job_id = ? AND row_index = ?",
		o.status, filled(o.action), filled(o.record), problems, id, o.index)
	return err
}

func (m *mark) store(ctx context.Context, tx *database.Tx, record string) error {
	_, err := database.Exec(ctx, tx, "UPDATE import_rows SET status = ?, action = ?, record_id = ?, errors = NULL, processed_at = CURRENT_TIMESTAMP(6) "+
		"WHERE import_job_id = ? AND row_index = ? AND status = ?", rowImported, m.action, record, m.job, m.index, rowPending)
	return err
}

func totalsOf(ctx context.Context, q database.Querier, id string) (totals imports.Totals, err error) {
	_, err = database.All(ctx, q, func(from database.Row) (none struct{}, err error) {
		var status rowStatus
		var action *string
		var count int64
		if err := from.Scan(&status, &action, &count); err != nil {
			return none, err
		}
		totals.Total += count
		switch {
		case status == rowPending:
			totals.Pending += count
		case status == rowImported && action != nil && *action == updated:
			totals.Updated += count
		case status == rowImported:
			totals.Imported += count
		case status == rowSkipped:
			totals.Skipped += count
		default:
			totals.Failed += count
		}
		return none, nil
	}, "SELECT status, action, COUNT(*) FROM import_rows WHERE import_job_id = ? GROUP BY status, action", id)
	return totals, err
}

func countRows(ctx context.Context, id string) (imports.Totals, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return imports.Totals{}, err
	}
	return totalsOf(ctx, db, id)
}

func saveTotals(ctx context.Context, known *job) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	written, err := payload.Encode(known.Totals)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE import_jobs SET totals = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?", string(written), known.ID)
	return err
}

func resetFailed(ctx context.Context, tx *database.Tx, id string) error {
	_, err := database.Exec(ctx, tx, "UPDATE import_rows SET status = 'pending', action = NULL, record_id = NULL, errors = NULL, processed_at = NULL WHERE import_job_id = ? AND status = 'failed'", id)
	return err
}

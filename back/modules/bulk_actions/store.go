package bulk_actions

import (
	"context"

	"aphel/access"
	"aphel/database"
	"aphel/httpapi"
	"aphel/table"
	"aphel/tenant"
)

var operations = table.New[operation]("bulk_operations")

func find(ctx context.Context, id string) (*operation, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return operations.Find(ctx, db, id)
}

func (o *operation) save(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return operations.Update(ctx, db, o)
}

func (o *operation) processed(ctx context.Context) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT record_id FROM bulk_operation_items WHERE operation_id = ?", o.ID)
}

func (o *operation) keep(ctx context.Context, result *item, progress bool) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	if !progress {
		return o.insert(ctx, db, result)
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := o.insert(ctx, tx, result); err != nil {
			return err
		}
		return operations.Update(ctx, tx, o)
	})
}

func (o *operation) insert(ctx context.Context, q database.Querier, result *item) error {
	_, err := database.Exec(ctx, q, "INSERT INTO bulk_operation_items (operation_id, record_id, outcome, code, message) VALUES (?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE outcome = VALUES(outcome), code = VALUES(code), message = VALUES(message)",
		o.ID, result.RecordID, result.Outcome, result.Code, result.Message)
	return err
}

func list(ctx context.Context, wanted status, page httpapi.Page) ([]view, int, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	chosen := func(statement *database.Statement) *database.Statement {
		statement.Add(" WHERE requested_by = ?", scope.UserID)
		if wanted != "" {
			statement.Add(" AND status = ?", wanted)
		}
		return statement
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], chosen(database.NewStatement("SELECT COUNT(*) FROM bulk_operations")))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := operations.Where(ctx, db, chosen(database.NewStatement("")).Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	shown := make([]view, len(found))
	for index := range found {
		shown[index] = found[index].shown()
	}
	return shown, *total, err
}

func (o *operation) report(ctx context.Context, outcome string, page httpapi.Page) ([]item, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	chosen := func(statement *database.Statement) *database.Statement {
		if outcome == "" {
			return statement.Add(" FROM bulk_operation_items WHERE operation_id = ? AND outcome <> ?", o.ID, succeededItem)
		}
		return statement.Add(" FROM bulk_operation_items WHERE operation_id = ? AND outcome = ?", o.ID, outcome)
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], chosen(database.NewStatement("SELECT COUNT(*)")))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, func(row database.Row) (found item, err error) {
		return found, row.Scan(&found.RecordID, &found.Outcome, &found.Code, &found.Message)
	}, chosen(database.NewStatement("SELECT record_id, outcome, code, message")).Add(" ORDER BY created_at, record_id LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

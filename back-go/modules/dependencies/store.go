package dependencies

import (
	"context"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

const dependenciesTable = "record_dependencies"

type dependency struct {
	ID         string       `db:"id,key"`
	RecordType string       `db:"record_type"`
	RecordID   string       `db:"record_id"`
	TargetType string       `db:"depends_on_type"`
	TargetID   string       `db:"depends_on_id"`
	CreatedBy  *string      `db:"created_by"`
	CreatedAt  clock.Moment `db:"created_at"`
}

var dependencyRows = table.New[dependency](dependenciesTable)

func (d *dependency) record() change.Ref { return change.Ref{Type: d.RecordType, ID: d.RecordID} }

func (d *dependency) target() change.Ref { return change.Ref{Type: d.TargetType, ID: d.TargetID} }

func insert(ctx context.Context, tx *database.Tx, row *dependency) (bool, error) {
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO record_dependencies (id, record_type, record_id, depends_on_type, depends_on_id, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		row.ID, row.RecordType, row.RecordID, row.TargetType, row.TargetID, row.CreatedBy, row.CreatedAt)
	return added > 0, err
}

func find(ctx context.Context, id string) (*dependency, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return dependencyRows.Find(ctx, db, id)
}

func remove(ctx context.Context, tx *database.Tx, id string) (bool, error) {
	removed, err := database.Exec(ctx, tx, "DELETE FROM record_dependencies WHERE id = ?", id)
	return removed > 0, err
}

func targetsOf(ctx context.Context, of change.Ref) ([]dependency, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return dependencyRows.Select(ctx, db, "WHERE record_type = ? AND record_id = ? ORDER BY created_at, id", of.Type, of.ID)
}

func dependentsOf(ctx context.Context, of change.Ref) ([]dependency, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return dependencyRows.Select(ctx, db, "WHERE depends_on_type = ? AND depends_on_id = ? ORDER BY created_at, id", of.Type, of.ID)
}

func countOf(ctx context.Context, tx *database.Tx, of change.Ref) (int, error) {
	total, err := database.First(ctx, tx, database.Value[int], "SELECT COUNT(*) FROM record_dependencies WHERE record_type = ? AND record_id = ?", of.Type, of.ID)
	if err != nil {
		return 0, err
	}
	return *total, nil
}

func among(statement *database.Statement, records []change.Ref) *database.Statement {
	statement.Add("(")
	for index, one := range records {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?)", one.Type, one.ID)
	}
	return statement.Add(")")
}

func edges(ctx context.Context, q database.Querier, from []change.Ref) (map[change.Ref][]change.Ref, error) {
	type edge struct{ from, to change.Ref }
	found, err := database.Select(ctx, q, func(row database.Row) (one edge, err error) {
		return one, row.Scan(&one.from.Type, &one.from.ID, &one.to.Type, &one.to.ID)
	}, among(database.NewStatement("SELECT record_type, record_id, depends_on_type, depends_on_id FROM record_dependencies WHERE (record_type, record_id) IN "), from))
	targets := map[change.Ref][]change.Ref{}
	for _, one := range found {
		targets[one.from] = append(targets[one.from], one.to)
	}
	return targets, err
}

func forget(ctx context.Context, tx *database.Tx, of change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM record_dependencies WHERE (record_type = ? AND record_id = ?) OR (depends_on_type = ? AND depends_on_id = ?)", of.Type, of.ID, of.Type, of.ID)
	return err
}

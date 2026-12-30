package segments

import (
	"context"

	cleanup "aphel/contracts/reference_cleanup"
	contract "aphel/contracts/segments"
	"aphel/database"
	"aphel/query"
	"aphel/table"
	"aphel/tenant"
)

var segments = table.New[Segment]("segments")

func ofType(ctx context.Context, kind string) ([]Segment, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		return segments.Select(ctx, db, "ORDER BY record_type, name, id")
	}
	return segments.Select(ctx, db, "WHERE record_type = ? ORDER BY record_type, name, id", kind)
}

func countOf(ctx context.Context, kind string) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM segments WHERE record_type = ?", kind)
	if err != nil {
		return 0, err
	}
	return *total, nil
}

func find(ctx context.Context, id string) (*Segment, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return segments.Find(ctx, db, id)
}

func nameTaken(ctx context.Context, segment *Segment) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM segments WHERE record_type = ? AND name = ? AND id <> ?", segment.RecordType, segment.Name, segment.ID)
}

func dropped(ctx context.Context, q database.Querier, segment *Segment) error {
	if err := segments.Delete(ctx, q, segment); err != nil {
		return err
	}
	return cleanup.Removed(ctx, q.(*database.Tx), contract.RecordType, segment.ID)
}

func source(ctx context.Context, id string) (*query.SavedFilter, error) {
	segment, err := find(ctx, id)
	if err != nil || segment == nil {
		return nil, err
	}
	return &query.SavedFilter{Type: segment.RecordType, Filter: &segment.Filter}, nil
}

func keys(ctx context.Context) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Pairs(ctx, db, "SELECT id, CONCAT(record_type, '/', name) FROM segments")
}

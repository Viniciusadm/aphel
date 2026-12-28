package scoring

import (
	"context"
	"encoding/json"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

var (
	models   = table.New[Model]("scoring_models")
	criteria = table.New[Criterion]("scoring_criteria")
)

const criterionColumns = 11

func read(ctx context.Context, rest string, arguments ...any) ([]Model, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := models.Select(ctx, db, rest, arguments...)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	ids, places := make([]string, len(found)), make(map[string]int, len(found))
	for index := range found {
		found[index].Criteria = []Criterion{}
		ids[index], places[found[index].ID] = found[index].ID, index
	}
	owned, err := criteria.Where(ctx, db, database.NewStatement("WHERE model_id IN ").AddList(ids).Add(" ORDER BY position, `key`"))
	for _, criterion := range owned {
		place := places[criterion.ModelID]
		found[place].Criteria = append(found[place].Criteria, criterion)
	}
	return found, err
}

const inOrder = " ORDER BY record_type, is_primary DESC, name, id"

func everyModel(ctx context.Context) ([]Model, error) { return read(ctx, inOrder) }

func activeModels(ctx context.Context) ([]Model, error) {
	return read(ctx, "WHERE is_active = TRUE"+inOrder)
}

func modelsOf(ctx context.Context, kind string) ([]Model, error) {
	return read(ctx, "WHERE record_type = ?"+inOrder, kind)
}

func activeOf(ctx context.Context, kind string) ([]Model, error) {
	return read(ctx, "WHERE record_type = ? AND is_active = TRUE"+inOrder, kind)
}

func modelByID(ctx context.Context, id string) (*Model, error) {
	found, err := read(ctx, "WHERE id = ?", id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func outlines(ctx context.Context) ([]Model, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return models.Select(ctx, db, inOrder)
}

func insertModel(ctx context.Context, tx *database.Tx, model *Model) error {
	if err := clearPrimary(ctx, tx, model); err != nil {
		return err
	}
	if err := models.Insert(ctx, tx, model); err != nil {
		return err
	}
	return saveCriteria(ctx, tx, model)
}

func updateModel(ctx context.Context, tx *database.Tx, model *Model) error {
	if err := clearPrimary(ctx, tx, model); err != nil {
		return err
	}
	if err := models.Update(ctx, tx, model); err != nil {
		return err
	}
	kept := make([]string, len(model.Criteria))
	for index, criterion := range model.Criteria {
		kept[index] = criterion.ID
	}
	removal := database.NewStatement("DELETE FROM scoring_criteria WHERE model_id = ?", model.ID)
	if len(kept) > 0 {
		removal.Add(" AND id NOT IN ").AddList(kept)
	}
	if _, err := database.Run(ctx, tx, removal); err != nil {
		return err
	}
	return saveCriteria(ctx, tx, model)
}

func clearPrimary(ctx context.Context, tx *database.Tx, model *Model) error {
	if !model.Primary {
		return nil
	}
	_, err := database.Exec(ctx, tx, "UPDATE scoring_models SET is_primary = FALSE WHERE record_type = ? AND id <> ? AND is_primary = TRUE", model.RecordType, model.ID)
	return err
}

func saveCriteria(ctx context.Context, tx *database.Tx, model *Model) error {
	if len(model.Criteria) == 0 {
		return nil
	}
	s := database.NewStatement("INSERT INTO scoring_criteria (id, model_id, `key`, label, kind, filter, `signal`, points, max_points, decay_days, position) VALUES ")
	for index := range model.Criteria {
		c := &model.Criteria[index]
		c.ModelID = model.ID
		filter, err := database.OptionalJSON(c.Filter)
		if err != nil {
			return err
		}
		if index > 0 {
			s.Add(", ")
		}
		s.Add("("+database.Marks(criterionColumns)+")", c.ID, c.ModelID, c.Key, c.Label, c.Kind, filter, c.Signal, c.Points, c.MaxPoints, c.DecayDays, c.Position)
	}
	s.Add(" ON DUPLICATE KEY UPDATE `key` = VALUES(`key`), label = VALUES(label), kind = VALUES(kind), filter = VALUES(filter), `signal` = VALUES(`signal`), " +
		"points = VALUES(points), max_points = VALUES(max_points), decay_days = VALUES(decay_days), position = VALUES(position)")
	_, err := database.Run(ctx, tx, s)
	return err
}

func markRecalculated(ctx context.Context, id string, at time.Time) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE scoring_models SET recalculated_at = ? WHERE id = ?", at, id)
	return err
}

func recordSignals(ctx context.Context, tx *database.Tx, records []change.Ref, signal Signal, source string, event *string, at time.Time) (bool, error) {
	s := database.NewStatement("INSERT IGNORE INTO scoring_signals (id, record_type, record_id, `signal`, source_key, event_id, occurred_at) VALUES ")
	for index, subject := range records {
		if index > 0 {
			s.Add(", ")
		}
		s.Add("(?, ?, ?, ?, ?, ?, ?)", clock.NewID(), subject.Type, subject.ID, signal, source, event, at)
	}
	added, err := database.Run(ctx, tx, s)
	return added > 0, err
}

func forget(ctx context.Context, tx *database.Tx, subject change.Ref, signals bool) error {
	if signals {
		if _, err := database.Exec(ctx, tx, "DELETE FROM scoring_signals WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID); err != nil {
			return err
		}
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM record_scores WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

func signalsOf(columns, kind string, signals []string, since *time.Time) *database.Statement {
	s := database.NewStatement("SELECT "+columns+" FROM scoring_signals WHERE record_type = ? AND `signal` IN ", kind).AddList(signals)
	if since != nil {
		s.Add(" AND occurred_at >= ?", *since)
	}
	return s
}

func happened(ctx context.Context, kind string, records, signals []string, since *time.Time) ([]occurrence, error) {
	if len(records) == 0 || len(signals) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, func(row database.Row) (found occurrence, err error) {
		return found, row.Scan(&found.record, &found.signal, &found.at)
	}, signalsOf("record_id, `signal`, occurred_at", kind, signals, since).Add(" AND record_id IN ").AddList(records))
}

func signalled(ctx context.Context, kind string, signals []string, since *time.Time) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string], signalsOf("DISTINCT record_id", kind, signals, since))
}

func scoredRecords(ctx context.Context, model string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT record_id FROM record_scores WHERE model_id = ?", model)
}

const scoreColumns = "SELECT model_id, record_id, score, band, explanation, calculated_at FROM record_scores WHERE "

func scanResult(row database.Row) (model string, found *result, err error) {
	var explanation []byte
	found = &result{}
	if err := row.Scan(&model, &found.record, &found.score, &found.band, &explanation, &found.at); err != nil {
		return "", nil, err
	}
	return model, found, json.Unmarshal(explanation, &found.explanation)
}

func lockScores(ctx context.Context, tx *database.Tx, model string, records []string) (map[string]*result, error) {
	known := map[string]*result{}
	_, err := database.Select(ctx, tx, func(row database.Row) (string, error) {
		_, found, err := scanResult(row)
		if err == nil {
			known[found.record] = found
		}
		return "", err
	}, database.NewStatement(scoreColumns+"model_id = ? AND record_id IN ", model).AddList(records).Add(" FOR UPDATE"))
	return known, err
}

func scoresOf(ctx context.Context, subject change.Ref) (map[string]*result, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	known := map[string]*result{}
	_, err = database.All(ctx, db, func(row database.Row) (string, error) {
		model, found, err := scanResult(row)
		known[model] = found
		return model, err
	}, scoreColumns+"record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return known, err
}

func saveScores(ctx context.Context, tx *database.Tx, model *Model, results []*result) error {
	if len(results) == 0 {
		return nil
	}
	s := database.NewStatement("INSERT INTO record_scores (model_id, record_type, record_id, score, band, explanation, calculated_at) VALUES ")
	for index, found := range results {
		explanation, err := database.JSON(append([]Contribution{}, found.explanation...))
		if err != nil {
			return err
		}
		if index > 0 {
			s.Add(", ")
		}
		s.Add("(?, ?, ?, ?, ?, ?, ?)", model.ID, model.RecordType, found.record, found.score, found.band, explanation, found.at)
	}
	_, err := database.Run(ctx, tx, s.Add(" ON DUPLICATE KEY UPDATE score = VALUES(score), band = VALUES(band), explanation = VALUES(explanation), calculated_at = VALUES(calculated_at)"))
	return err
}

func deleteScores(ctx context.Context, tx *database.Tx, model string, records []string) error {
	if len(records) == 0 {
		return nil
	}
	_, err := database.Run(ctx, tx, database.NewStatement("DELETE FROM record_scores WHERE model_id = ? AND record_id IN ", model).AddList(records))
	return err
}

package workflow

import (
	"context"
	"fmt"
	"strings"

	"aphel/clock"
	contract "aphel/contracts/workflow"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

var (
	pipelines = table.New[contract.Pipeline]("workflow")
	stages    = table.New[contract.PipelineStage]("workflow_stages")
	reasons   = table.New[contract.Reason]("lost_reasons")
)

const (
	byPosition    = " ORDER BY position, id"
	stagesInOrder = " ORDER BY pipeline_id, position, id"
)

type joinedKey struct{}

func joining(ctx context.Context, tx *database.Tx) context.Context {
	return context.WithValue(ctx, joinedKey{}, tx)
}

func querier(ctx context.Context) (database.Querier, error) {
	if tx, joined := ctx.Value(joinedKey{}).(*database.Tx); joined {
		return tx, nil
	}
	return tenant.DB(ctx)
}

func transaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	if tx, joined := ctx.Value(joinedKey{}).(*database.Tx); joined {
		return work(ctx, tx)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func selected[T any](ctx context.Context, from *table.Table[T], rest string, arguments ...any) ([]T, error) {
	db, err := querier(ctx)
	if err != nil {
		return nil, err
	}
	return from.Select(ctx, db, rest, arguments...)
}

func first[T any](ctx context.Context, from *table.Table[T], rest string, arguments ...any) (*T, error) {
	found, err := selected(ctx, from, rest+" LIMIT 1", arguments...)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func pipelinesOf(ctx context.Context, recordType string) ([]contract.Pipeline, error) {
	return selected(ctx, pipelines, "WHERE record_type = ?"+byPosition, recordType)
}

func allPipelines(ctx context.Context) ([]contract.Pipeline, error) {
	return selected(ctx, pipelines, "ORDER BY record_type, position, id")
}

func pipelineByID(ctx context.Context, id string) (*contract.Pipeline, error) {
	return first(ctx, pipelines, "WHERE id = ?", id)
}

func defaultPipeline(ctx context.Context, recordType string) (*contract.Pipeline, error) {
	return first(ctx, pipelines, "WHERE record_type = ? AND is_active ORDER BY is_default DESC, position, id", recordType)
}

func stagesOf(ctx context.Context, pipelineIDs ...string) ([]contract.PipelineStage, error) {
	if len(pipelineIDs) == 0 {
		return nil, nil
	}
	return selected(ctx, stages, "WHERE pipeline_id IN ("+database.Marks(len(pipelineIDs))+")"+stagesInOrder, database.Arguments(pipelineIDs)...)
}

func allStages(ctx context.Context) ([]contract.PipelineStage, error) {
	return selected(ctx, stages, stagesInOrder)
}

func stageByID(ctx context.Context, id string) (*contract.PipelineStage, error) {
	return first(ctx, stages, "WHERE id = ?", id)
}

func stagesByID(ctx context.Context, ids ...string) (map[string]*contract.PipelineStage, error) {
	found, err := selected(ctx, stages, "WHERE id IN ("+database.Marks(len(ids))+")", database.Arguments(ids)...)
	known := make(map[string]*contract.PipelineStage, len(found))
	for index := range found {
		known[found[index].ID] = &found[index]
	}
	return known, err
}

func ownersOf(ctx context.Context, pipelineID, stageID string) (owners [2]*string, err error) {
	db, err := querier(ctx)
	if err != nil {
		return owners, err
	}
	_, err = database.First(ctx, db, func(row database.Row) (none struct{}, err error) {
		return none, row.Scan(&owners[0], &owners[1])
	}, "SELECT (SELECT record_type FROM workflow WHERE id = ?), "+
		"(SELECT p.record_type FROM workflow_stages s JOIN workflow p ON p.id = s.pipeline_id WHERE s.id = ?)", pipelineID, stageID)
	return owners, err
}

func stageNames(ctx context.Context, ids []string) (map[string]string, error) {
	names := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	db, err := querier(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.All(ctx, db, func(row database.Row) (found [2]string, err error) {
		return found, row.Scan(&found[0], &found[1])
	}, "SELECT id, name FROM workflow_stages WHERE id IN ("+database.Marks(len(ids))+")", database.Arguments(ids)...)
	for _, pair := range found {
		names[pair[0]] = pair[1]
	}
	return names, err
}

func allReasons(ctx context.Context) ([]contract.Reason, error) {
	return selected(ctx, reasons, byPosition)
}

func reasonByID(ctx context.Context, id string) (*contract.Reason, error) {
	return first(ctx, reasons, "WHERE id = ?", id)
}

func existingTeams(ctx context.Context, ids []string) ([]string, error) {
	db, err := querier(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT id FROM teams WHERE id IN ("+database.Marks(len(ids))+")", database.Arguments(ids)...)
}

func replaceTeams(ctx context.Context, tx *database.Tx, pipelineID string, teamIDs []string) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM workflow_teams WHERE pipeline_id = ?", pipelineID); err != nil {
		return err
	}
	return restrict(ctx, tx, pipelineID, teamIDs)
}

func restrict(ctx context.Context, tx *database.Tx, pipelineID string, teamIDs []string) error {
	if len(teamIDs) == 0 {
		return nil
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO workflow_teams (pipeline_id, team_id) SELECT p.id, t.id FROM workflow p JOIN teams t WHERE p.id = ? AND t.id IN ("+
		database.Marks(len(teamIDs))+")", append([]any{pipelineID}, database.Arguments(teamIDs)...)...)
	return err
}

func makeDefault(ctx context.Context, tx *database.Tx, pipeline *contract.Pipeline) error {
	_, err := database.Exec(ctx, tx, "UPDATE workflow SET is_default = (id = ?) WHERE record_type = ?", pipeline.ID, pipeline.RecordType)
	return err
}

func reorder(ctx context.Context, tx *database.Tx, name string, ordered []string) error {
	if len(ordered) == 0 {
		return nil
	}
	var statement strings.Builder
	statement.WriteString("UPDATE " + name + " SET position = CASE id")
	arguments := make([]any, 0, 2*len(ordered))
	for position, id := range ordered {
		fmt.Fprintf(&statement, " WHEN ? THEN %d", position)
		arguments = append(arguments, id)
	}
	statement.WriteString(" ELSE position END WHERE id IN (" + database.Marks(len(ordered)) + ")")
	_, err := database.Exec(ctx, tx, statement.String(), append(arguments, database.Arguments(ordered)...)...)
	return err
}

func parsed(written string, missing error) (string, error) {
	id, ok := clock.ParseID(written)
	if !ok {
		return "", missing
	}
	return id, nil
}

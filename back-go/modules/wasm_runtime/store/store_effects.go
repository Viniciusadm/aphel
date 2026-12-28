package store

import (
	"context"
	"encoding/json"

	"aphel/authority"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
)

const (
	Pending   = "pending"
	Sending   = "sending"
	Completed = "completed"
	failed    = "failed"
)

type Effect struct {
	ID          string
	Plugin      string
	ExecutionID string
	Key         string
	Command     json.RawMessage
	Authority   *authority.Authority
	Execution   *change.Execution
	Status      string
}

func missing() error { return fault.New(fault.Internal, "", "a stored plugin execution is missing") }

func one[T any](found *T, err error) (*T, error) {
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func LockedEffectCount(ctx context.Context, tx *database.Tx, plugin, execution string) (uint32, error) {
	if _, err := database.Exec(ctx, tx, "INSERT IGNORE INTO plugins_effect_limits (plugin_key, execution_id) VALUES (?, ?)", plugin, execution); err != nil {
		return 0, err
	}
	found, err := one(database.First(ctx, tx, database.Value[uint32],
		"SELECT effect_count FROM plugins_effect_limits WHERE plugin_key = ? AND execution_id = ? FOR UPDATE", plugin, execution))
	if err != nil {
		return 0, err
	}
	return *found, nil
}

func InsertEffect(ctx context.Context, tx *database.Tx, effect *Effect) (bool, error) {
	permitted, err := database.JSON(effect.Authority)
	if err != nil {
		return false, err
	}
	execution, err := database.JSON(effect.Execution)
	if err != nil {
		return false, err
	}
	added, err := database.Exec(ctx, tx, "INSERT IGNORE INTO plugins_effects (id, plugin_key, execution_id, effect_key, command, authority, execution) VALUES (?, ?, ?, ?, ?, ?, ?)",
		effect.ID, effect.Plugin, effect.ExecutionID, effect.Key, string(effect.Command), permitted, execution)
	return added != 0, err
}

func CountEffect(ctx context.Context, tx *database.Tx, plugin, execution string) error {
	_, err := database.Exec(ctx, tx, "UPDATE plugins_effect_limits SET effect_count = effect_count + 1 WHERE plugin_key = ? AND execution_id = ?", plugin, execution)
	return err
}

func LockEffect(ctx context.Context, tx *database.Tx, plugin, execution, key string) (*Effect, error) {
	return one(database.First(ctx, tx, func(row database.Row) (found Effect, err error) {
		return found, row.Scan(&found.ID, &found.Command)
	}, "SELECT id, command FROM plugins_effects WHERE plugin_key = ? AND execution_id = ? AND effect_key = ? FOR UPDATE", plugin, execution, key))
}

func FindEffect(ctx context.Context, q database.Querier, id string) (*Effect, error) {
	return one(database.First(ctx, q, func(row database.Row) (Effect, error) {
		found := Effect{ID: id}
		var permitted database.Stored[*authority.Authority]
		var execution database.Stored[*change.Execution]
		err := row.Scan(&found.Plugin, &found.Command, &permitted, &execution, &found.Status)
		found.Authority, found.Execution = permitted.Value, execution.Value
		return found, err
	}, "SELECT plugin_key, command, authority, execution, status FROM plugins_effects WHERE id = ?", id))
}

func FailEffect(ctx context.Context, q database.Querier, id, message string) error {
	_, err := database.Exec(ctx, q, "UPDATE plugins_effects SET last_error = ? WHERE id = ?", message, id)
	return err
}

func ClaimSending(ctx context.Context, q database.Querier, id string) (bool, error) {
	changed, err := database.Exec(ctx, q, "UPDATE plugins_effects SET status = 'sending' WHERE id = ? AND status = 'pending'", id)
	return changed == 1, err
}

func CompleteEffect(ctx context.Context, q database.Querier, id string, result any) error {
	written, err := optionalJSON(result)
	if err == nil {
		_, err = database.Exec(ctx, q, "UPDATE plugins_effects SET result = COALESCE(?, result), status = 'completed', completed_at = UTC_TIMESTAMP(6), last_error = NULL WHERE id = ?", written, id)
	}
	return err
}

func EffectResult(ctx context.Context, q database.Querier, plugin, id string) (json.RawMessage, error) {
	found, err := database.First(ctx, q, database.Value[[]byte],
		"SELECT result FROM plugins_effects WHERE id = ? AND plugin_key = ?", id, plugin)
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

type Execution struct {
	ID        string
	Plugin    string
	Source    string
	Input     json.RawMessage
	Execution *change.Execution
	Status    string
}

func scanExecution(row database.Row) (found Execution, err error) {
	var execution database.Stored[*change.Execution]
	err = row.Scan(&found.ID, &found.Plugin, &found.Source, &found.Input, &execution, &found.Status)
	found.Execution = execution.Value
	return found, err
}

const selectExecution = "SELECT id, plugin_key, source_key, input, execution, status FROM plugins_executions"

func RecordExecution(ctx context.Context, q database.Querier, started *Execution) (added bool, err error) {
	execution, err := database.JSON(started.Execution)
	if err != nil {
		return false, err
	}
	input := started.Input
	if input == nil {
		input = json.RawMessage("{}")
	}
	count, err := database.Exec(ctx, q, "INSERT IGNORE INTO plugins_executions (id, plugin_key, source_key, input, execution) VALUES (?, ?, ?, ?, ?)",
		started.ID, started.Plugin, started.Source, string(input), execution)
	return count > 0, err
}

func ExecutionOf(ctx context.Context, q database.Querier, plugin, source string) (*Execution, error) {
	return one(database.First(ctx, q, scanExecution, selectExecution+" WHERE plugin_key = ? AND source_key = ?", plugin, source))
}

func LockExecution(ctx context.Context, tx *database.Tx, id string) (*Execution, error) {
	return one(database.First(ctx, tx, scanExecution, selectExecution+" WHERE id = ? FOR UPDATE", id))
}

func LockExecutionOf(ctx context.Context, tx *database.Tx, plugin, source string) (*Execution, error) {
	return one(database.First(ctx, tx, scanExecution, selectExecution+" WHERE plugin_key = ? AND source_key = ? FOR UPDATE", plugin, source))
}

func CompleteExecution(ctx context.Context, q database.Querier, id string) error {
	_, err := database.Exec(ctx, q, "UPDATE plugins_executions SET status = 'completed', completed_at = UTC_TIMESTAMP(6), last_error = NULL WHERE id = ?", id)
	return err
}

func FailExecution(ctx context.Context, q database.Querier, id, message string) error {
	_, err := database.Exec(ctx, q, "UPDATE plugins_executions SET last_error = ? WHERE id = ?", message, id)
	return err
}

func KnownSources(ctx context.Context, q database.Querier, plugin string, sources []string) ([]string, error) {
	if len(sources) == 0 {
		return nil, nil
	}
	return database.Select(ctx, q, database.Value[string],
		database.NewStatement("SELECT source_key FROM plugins_executions WHERE plugin_key = ? AND source_key IN ", plugin).AddList(sources))
}

type Query struct {
	Plugin      string
	ExecutionID string
	Operation   string
	InputHash   string
}

type StoredQuery struct {
	Status    string
	Output    json.RawMessage
	Authority string
}

const queryFilter = " WHERE plugin_key = ? AND execution_id = ? AND operation = ? AND input_hash = ?"

func (q *Query) arguments(first ...any) []any {
	return append(first, q.Plugin, q.ExecutionID, q.Operation, q.InputHash)
}

func (q *Query) Start(ctx context.Context, db database.Querier, authorityHash string) (bool, error) {
	added, err := database.Exec(ctx, db, "INSERT IGNORE INTO plugins_external_queries (plugin_key, execution_id, operation, input_hash, authority_hash) VALUES (?, ?, ?, ?, ?)",
		append(q.arguments(), authorityHash)...)
	return added != 0, err
}

func (q *Query) Find(ctx context.Context, db database.Querier) (*StoredQuery, error) {
	return one(database.First(ctx, db, func(row database.Row) (found StoredQuery, err error) {
		var output []byte
		err = row.Scan(&found.Status, &output, &found.Authority)
		found.Output = output
		return found, err
	}, "SELECT status, output, authority_hash FROM plugins_external_queries"+queryFilter, q.arguments()...))
}

func (q *Query) Complete(ctx context.Context, db database.Querier, output any) error {
	written, err := database.JSON(output)
	if err != nil {
		return err
	}
	return q.settle(ctx, db, Completed, &written)
}

func (q *Query) Fail(ctx context.Context, db database.Querier) error {
	return q.settle(ctx, db, failed, nil)
}

func (q *Query) settle(ctx context.Context, db database.Querier, status string, output *string) error {
	_, err := database.Exec(ctx, db, "UPDATE plugins_external_queries SET status = ?, output = ?, completed_at = UTC_TIMESTAMP(6)"+queryFilter, q.arguments(status, output)...)
	return err
}

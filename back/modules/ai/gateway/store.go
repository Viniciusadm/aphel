package gateway

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
	"aphel/text"
)

type modelRow struct {
	Profile string
	Model
}

func readProfile(row database.Row) (Profile, error) {
	profile := Profile{Models: []Model{}}
	return profile, row.Scan(&profile.ID, &profile.Name, &profile.Protocol, &profile.Address, &profile.Active, &profile.Created, &profile.Updated)
}

func readModel(row database.Row) (modelRow, error) {
	var found modelRow
	var capabilities database.Stored[[]ai.Capability]
	err := row.Scan(&found.ID, &found.Profile, &found.Model.Model, &found.Label, &capabilities, &found.InputPrice, &found.OutputPrice, &found.AudioPrice)
	found.Capabilities = []ai.Capability{}
	for _, capability := range capabilities.Value {
		for _, known := range ai.Capabilities {
			if capability == known {
				found.Capabilities = append(found.Capabilities, known)
			}
		}
	}
	return found, err
}

func storedProfiles(ctx context.Context, q database.Querier) ([]Profile, error) {
	profiles, err := database.All(ctx, q, readProfile, "SELECT id, name, protocol, base_url, is_active, created_at, updated_at FROM ai_profiles ORDER BY name, id")
	if err != nil {
		return nil, err
	}
	models, err := database.All(ctx, q, readModel, `SELECT id, profile_id, model, label, capabilities, input_price, output_price, audio_minute_price
		FROM ai_models ORDER BY position, model`)
	positions := make(map[string]int, len(profiles))
	for index := range profiles {
		positions[profiles[index].ID] = index
	}
	for _, found := range models {
		if position, known := positions[found.Profile]; known {
			profiles[position].Models = append(profiles[position].Models, found.Model)
		}
	}
	return profiles, err
}

func nameTaken(ctx context.Context, name, except string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	owner, err := database.First(ctx, db, database.Value[string], "SELECT id FROM ai_profiles WHERE name = ?", name)
	return owner != nil && *owner != except, err
}

func saveProfile(ctx context.Context, tx *database.Tx, profile *Profile) error {
	_, err := database.Exec(ctx, tx, `INSERT INTO ai_profiles (id, name, protocol, base_url, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE name = VALUES(name), protocol = VALUES(protocol), base_url = VALUES(base_url), is_active = VALUES(is_active), updated_at = VALUES(updated_at)`,
		profile.ID, profile.Name, profile.Protocol, profile.Address, profile.Active, profile.Created, profile.Updated)
	if err != nil {
		return err
	}
	stale := database.NewStatement("DELETE FROM ai_models WHERE profile_id = ?", profile.ID)
	if len(profile.Models) > 0 {
		kept := make([]string, len(profile.Models))
		for index := range profile.Models {
			kept[index] = profile.Models[index].ID
		}
		stale.Add(" AND id NOT IN ("+database.Marks(len(kept))+")", database.Arguments(kept)...)
	}
	if _, err := database.Run(ctx, tx, stale); err != nil || len(profile.Models) == 0 {
		return err
	}
	written := database.NewStatement("INSERT INTO ai_models (id, profile_id, model, label, capabilities, input_price, output_price, audio_minute_price, position) VALUES ")
	for position := range profile.Models {
		model := &profile.Models[position]
		capabilities, err := database.JSON(model.Capabilities)
		if err != nil {
			return err
		}
		if position > 0 {
			written.Add(", ")
		}
		written.Add("("+database.Marks(9)+")", model.ID, profile.ID, model.Model, model.Label, capabilities, model.InputPrice, model.OutputPrice, model.AudioPrice, position)
	}
	written.Add(` ON DUPLICATE KEY UPDATE model = VALUES(model), label = VALUES(label), capabilities = VALUES(capabilities), input_price = VALUES(input_price),
		output_price = VALUES(output_price), audio_minute_price = VALUES(audio_minute_price), position = VALUES(position)`)
	_, err = database.Run(ctx, tx, written)
	return err
}

func removeProfile(ctx context.Context, tx *database.Tx, id string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM ai_profiles WHERE id = ?", id)
	return err
}

var keptRoutes = table.New[route]("ai_routes")

func storedRoutes(ctx context.Context, q database.Querier) ([]route, error) {
	return keptRoutes.Select(ctx, q, "ORDER BY target")
}

func saveRoutes(ctx context.Context, tx *database.Tx, proposed []route) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM ai_routes"); err != nil || len(proposed) == 0 {
		return err
	}
	written := database.NewStatement("INSERT INTO ai_routes (target, model_ids, enabled, updated_at) VALUES ")
	for index := range proposed {
		models, err := database.JSON(proposed[index].Models)
		if err != nil {
			return err
		}
		if index > 0 {
			written.Add(", ")
		}
		written.Add("(?, ?, ?, UTC_TIMESTAMP(6))", proposed[index].Target, models, proposed[index].Enabled)
	}
	_, err := database.Run(ctx, tx, written)
	return err
}

func countCall(ctx context.Context, day string, limit int) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	if _, err := database.Exec(ctx, db, "INSERT INTO ai_usage (day, calls) VALUES (?, 0) ON DUPLICATE KEY UPDATE calls = calls", day); err != nil {
		return false, err
	}
	counted, err := database.Exec(ctx, db, "UPDATE ai_usage SET calls = calls + 1 WHERE day = ? AND calls < ?", day, limit)
	return counted > 0, err
}

func UsedOn(ctx context.Context, day string) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	calls, err := database.First(ctx, db, database.Value[int], "SELECT calls FROM ai_usage WHERE day = ?", day)
	if err != nil || calls == nil {
		return 0, err
	}
	return *calls, nil
}

type call struct {
	ID           string       `db:"id,key" json:"id"`
	User         *string      `db:"user_id" json:"user_id"`
	Task         string       `db:"task" json:"task"`
	Profile      *string      `db:"profile_id" json:"-"`
	Provider     string       `db:"provider" json:"provider"`
	Model        string       `db:"model" json:"model"`
	Status       string       `db:"status" json:"status"`
	InputTokens  *int64       `db:"input_tokens" json:"input_tokens"`
	OutputTokens *int64       `db:"output_tokens" json:"output_tokens"`
	AudioSeconds *int64       `db:"audio_seconds" json:"-"`
	Milliseconds int64        `db:"duration_ms" json:"duration_ms"`
	Error        *string      `db:"error_code" json:"error_code"`
	RecordType   *string      `db:"record_type" json:"record_type"`
	RecordID     *string      `db:"record_id" json:"record_id"`
	Correlation  *string      `db:"correlation_id" json:"correlation_id"`
	Attempt      int          `db:"attempt" json:"attempt"`
	Cost         *Cost        `db:"cost_usd" json:"cost_usd"`
	Created      clock.Moment `db:"created_at" json:"created_at"`
}

var calls = table.New[call]("ai_calls")

func (c *call) cut() {
	c.Task, c.Provider, c.Model = text.Cut(c.Task, 100), text.Cut(c.Provider, 80), text.Cut(c.Model, 120)
	for _, limited := range []struct {
		value *string
		most  int
	}{{c.RecordType, 100}, {c.RecordID, 36}, {c.Correlation, 100}} {
		if limited.value != nil {
			*limited.value = text.Cut(*limited.value, limited.most)
		}
	}
}

func keepCall(ctx context.Context, made *call) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	made.cut()
	return calls.Insert(ctx, db, made)
}

type callFilter struct{ task, status string }

func listCalls(ctx context.Context, filter callFilter, offset, limit int) (found []call, total int, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	where := database.NewStatement("WHERE 1 = 1")
	if filter.task != "" {
		where.Add(" AND task = ?", filter.task)
	}
	if filter.status != "" {
		where.Add(" AND status = ?", filter.status)
	}
	counted, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM ai_calls ").Append(where))
	if err != nil {
		return nil, 0, err
	}
	page := database.NewStatement("SELECT "+calls.Columns()+" FROM ai_calls ").Append(where).Add(" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", limit, offset)
	found, err = database.Select(ctx, db, func(row database.Row) (made call, err error) {
		return made, row.Scan(calls.Targets(&made)...)
	}, page)
	return found, *counted, err
}

type Totals struct {
	Calls        int64 `json:"calls"`
	Errors       int64 `json:"errors"`
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
	Cost         Cost  `json:"cost_usd"`
}

func MonthTotals(ctx context.Context) (*Totals, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found Totals, err error) {
		return found, row.Scan(&found.Calls, &found.Errors, &found.InputTokens, &found.OutputTokens, &found.Cost)
	}, `SELECT COUNT(*), COALESCE(SUM(status = 'error'), 0), COALESCE(SUM(input_tokens), 0), COALESCE(SUM(output_tokens), 0), COALESCE(SUM(cost_usd), 0)
		FROM ai_calls WHERE created_at >= ?`, clock.Now().Add(-30*24*time.Hour))
}

func keepPayload(ctx context.Context, id string, request, response any, days int) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	asked, err := database.JSON(request)
	if err != nil {
		return err
	}
	var answered *string
	if response != nil {
		written, err := database.JSON(response)
		if err != nil {
			return err
		}
		answered = &written
	}
	_, err = database.Exec(ctx, db, "INSERT INTO ai_call_payloads (call_id, request, response, expires_at) VALUES (?, ?, ?, UTC_TIMESTAMP(6) + INTERVAL ? DAY)", id, asked, answered, days)
	return err
}

func PrunePayloads(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM ai_call_payloads WHERE expires_at < UTC_TIMESTAMP(6) LIMIT 5000")
	return err
}

func Purge(ctx context.Context, tx *database.Tx) error {
	for _, name := range []string{"ai_call_payloads", "ai_calls", "ai_usage", "ai_embeddings"} {
		if _, err := database.Exec(ctx, tx, "DELETE FROM "+name); err != nil {
			return err
		}
	}
	return nil
}

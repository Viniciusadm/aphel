package deals

import (
	"context"
	"time"

	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/query"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

func reading[T any](ctx context.Context, plan *query.Plan, columns, joins *database.Statement, rest string, arguments []any, scan func(database.Row) (T, error)) ([]T, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, scan, plan.Reading(columns, joins).Add(rest, arguments...))
}

func addStages(s *database.Statement, stages []workflow.PipelineStage) *database.Statement {
	s.Add("(")
	if len(stages) == 0 {
		s.Add("SELECT NULL AS id, NULL AS position WHERE FALSE")
	}
	for index, stage := range stages {
		if index > 0 {
			s.Add(" UNION ALL ")
		}
		s.Add("SELECT ? AS id, ? AS position", stage.ID, stage.Position)
	}
	return s.Add(")")
}

type funnelBucket struct {
	furthest *int
	status   string
	total    total
}

type total struct {
	count  int
	amount decimal.Decimal
}

func (t total) plus(other total) total {
	return total{t.count + other.count, t.amount.Add(other.amount)}
}

func funnelOf(ctx context.Context, plan *query.Plan, stages []workflow.PipelineStage) ([]funnelBucket, error) {
	joins := database.NewStatement(" LEFT JOIN (SELECT h.deal_id, MAX(ps.position) AS furthest FROM deal_stage_history h JOIN ")
	addStages(joins, stages).Add(" ps ON ps.id = h.stage_id GROUP BY h.deal_id) f ON f.deal_id = r.id LEFT JOIN ")
	addStages(joins, stages).Add(" cs ON cs.id = r.stage_id")
	columns := "CAST(GREATEST(COALESCE(f.furthest, cs.position), COALESCE(cs.position, f.furthest)) AS SIGNED) AS furthest_position, r.status, COUNT(*), COALESCE(SUM(r.amount_base), 0)"
	return reading(ctx, plan, database.NewStatement(columns), joins, " GROUP BY furthest_position, r.status", nil, func(row database.Row) (found funnelBucket, err error) {
		return found, row.Scan(&found.furthest, &found.status, &found.total.count, &found.total.amount)
	})
}

type stageLoss struct {
	stage *string
	total total
}

func lossesByStage(ctx context.Context, plan *query.Plan, stages []workflow.PipelineStage) ([]stageLoss, error) {
	joins := database.NewStatement(" LEFT JOIN (SELECT ranked.deal_id, ranked.stage_id FROM (SELECT h.deal_id, h.stage_id, " +
		"ROW_NUMBER() OVER (PARTITION BY h.deal_id ORDER BY h.entered_at DESC, h.id DESC) AS entry_rank FROM deal_stage_history h JOIN ")
	addStages(joins, stages).Add(" ps ON ps.id = h.stage_id) ranked WHERE ranked.entry_rank = 1) l ON l.deal_id = r.id")
	return reading(ctx, plan, database.NewStatement("l.stage_id, COUNT(*), COALESCE(SUM(r.amount_base), 0)"), joins, " GROUP BY l.stage_id", nil, func(row database.Row) (found stageLoss, err error) {
		return found, row.Scan(&found.stage, &found.total.count, &found.total.amount)
	})
}

type stageDuration struct {
	stage           string
	completed, open int
	average         *decimal.Decimal
	openAverage     *decimal.Decimal
}

func stageDurations(ctx context.Context, plan *query.Plan, pipeline string, stages []workflow.PipelineStage, starts, ends, now time.Time) ([]stageDuration, error) {
	columns := database.NewStatement("t.stage_id, CAST(SUM(t.exited_at IS NOT NULL) AS SIGNED), AVG(CASE WHEN t.exited_at IS NOT NULL THEN TIMESTAMPDIFF(SECOND, t.entered_at, t.exited_at) END), "+
		"CAST(SUM(t.exited_at IS NULL) AS SIGNED), AVG(CASE WHEN t.exited_at IS NULL THEN TIMESTAMPDIFF(SECOND, t.entered_at, ?) END)", now)
	joins := database.NewStatement(" JOIN (SELECT h.deal_id, h.stage_id, h.entered_at, LEAD(h.entered_at) OVER (PARTITION BY h.deal_id ORDER BY h.entered_at, h.id) AS exited_at "+
		"FROM deal_stage_history h WHERE h.deal_id IN (SELECT d.id FROM deals d WHERE d.pipeline_id = ?)) t ON t.deal_id = r.id JOIN ", pipeline)
	addStages(joins, stages).Add(" ps ON ps.id = t.stage_id")
	return reading(ctx, plan, columns, joins, " AND t.entered_at >= ? AND t.entered_at < ? GROUP BY t.stage_id", []any{starts, ends}, func(row database.Row) (found stageDuration, err error) {
		return found, row.Scan(&found.stage, &found.completed, &found.average, &found.open, &found.openAverage)
	})
}

type cycleTime struct {
	key     *string
	average *decimal.Decimal
}

func cycleTimes(ctx context.Context, plan *query.Plan, by dimension) ([]cycleTime, error) {
	key, rest := "NULL", " AND r.closed_at IS NOT NULL"
	var joins *database.Statement
	switch by {
	case byOwner:
		key = "r.owner_id"
	case bySource:
		key = "NULLIF(r.source, '')"
	case byPipeline:
		key = "r.pipeline_id"
	case byTeam:
		key, joins = "ot.team_id", database.NewStatement(" LEFT JOIN (SELECT tm.user_id, tm.team_id FROM team_memberships tm) ot ON ot.user_id = r.owner_id")
	}
	if by != "" {
		rest += " GROUP BY group_key"
	}
	return reading(ctx, plan, database.NewStatement(key+" AS group_key, AVG(TIMESTAMPDIFF(SECOND, r.created_at, r.closed_at))"), joins, rest, nil, func(row database.Row) (found cycleTime, err error) {
		return found, row.Scan(&found.key, &found.average)
	})
}

type openTotal struct {
	pipeline, stage string
	probability     *int
	total           total
}

func openTotals(ctx context.Context, plan *query.Plan) ([]openTotal, error) {
	return reading(ctx, plan, database.NewStatement("r.pipeline_id, r.stage_id, r.probability, COUNT(*), COALESCE(SUM(r.amount_base), 0)"), nil,
		" GROUP BY r.pipeline_id, r.stage_id, r.probability", nil, func(row database.Row) (found openTotal, err error) {
			return found, row.Scan(&found.pipeline, &found.stage, &found.probability, &found.total.count, &found.total.amount)
		})
}

func stageTotals(ctx context.Context, plan *query.Plan) (map[string]total, error) {
	type counted struct {
		stage string
		total total
	}
	rows, err := reading(ctx, plan, database.NewStatement("r.stage_id, COUNT(*), COALESCE(SUM(r.amount_base), 0)"), nil, " GROUP BY r.stage_id", nil, func(row database.Row) (one counted, err error) {
		return one, row.Scan(&one.stage, &one.total.count, &one.total.amount)
	})
	totals := make(map[string]total, len(rows))
	for _, one := range rows {
		totals[one.stage] = one.total
	}
	return totals, err
}

func lastTouches(ctx context.Context, ids []string) (map[string]time.Time, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	type touch struct {
		id string
		at time.Time
	}
	rows, err := database.Select(ctx, db, func(row database.Row) (one touch, err error) { return one, row.Scan(&one.id, &one.at) },
		database.NewStatement("SELECT id, GREATEST(updated_at, COALESCE(last_activity_at, updated_at)) FROM deals WHERE id IN ").AddList(ids))
	touched := make(map[string]time.Time, len(rows))
	for _, one := range rows {
		touched[one.id] = one.at
	}
	return touched, err
}

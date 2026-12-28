package deals

import (
	"context"
	"strconv"
	"time"

	"aphel/clock"
	"aphel/contracts/deals"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/query"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

func addCredited(s *database.Statement, credited deals.Credited) *database.Statement {
	if credited.UserID != "" {
		return s.Add("?", credited.UserID)
	}
	return s.Add("SELECT ctm.user_id FROM team_memberships ctm WHERE ctm.team_id = ?", credited.TeamID)
}

func addShare(s *database.Statement, credited deals.Credited) *database.Statement {
	s.Add("((COALESCE((SELECT SUM(csm.credit_percent) FROM deal_members csm WHERE csm.deal_id = r.id AND csm.user_id IN (")
	addCredited(s, credited).Add(")), 0) + CASE WHEN r.owner_id IN (")
	return addCredited(s, credited).Add(") THEN 100 - COALESCE((SELECT SUM(cso.credit_percent) FROM deal_members cso WHERE cso.deal_id = r.id), 0) ELSE 0 END) / 100)")
}

func addCreditedOnly(s *database.Statement, credited deals.Credited) *database.Statement {
	if !credited.Any() {
		return s
	}
	addCredited(s.Add(" AND (r.owner_id IN ("), credited).Add(") OR r.id IN (SELECT cfm.deal_id FROM deal_members cfm WHERE cfm.user_id IN (")
	return addCredited(s, credited).Add(")))")
}

func creditedTotal(ctx context.Context, plan *query.Plan, column string, credited deals.Credited) (found deals.CreditTotals, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return found, err
	}
	columns := addShare(database.NewStatement("COUNT(*), COALESCE(SUM(r."+database.Quote(column)+" * "), credited).Add("), 0)")
	totals, err := database.SelectFirst(ctx, db, func(row database.Row) (one deals.CreditTotals, err error) {
		return one, row.Scan(&one.Count, &one.Amount)
	},
		addShare(plan.Reading(columns, nil).Add(" AND "), credited).Add(" > 0"))
	if err != nil || totals == nil {
		return found, err
	}
	totals.Amount = totals.Amount.RoundBank(2)
	return *totals, nil
}

func chance(source deals.ProbabilitySource) string {
	if source == deals.OfStage {
		return "CAST(LEAST(fs.probability, 100) AS UNSIGNED)"
	}
	return "CAST(LEAST(COALESCE(r.probability, fs.probability), 100) AS UNSIGNED)"
}

func chancesJoin(stages []workflow.PipelineStage) *database.Statement {
	s := database.NewStatement(" JOIN (")
	if len(stages) == 0 {
		s.Add("SELECT NULL AS id, NULL AS name, CAST(0 AS UNSIGNED) AS probability WHERE FALSE")
	}
	for index, stage := range stages {
		if index > 0 {
			s.Add(" UNION ALL ")
		}
		s.Add("SELECT ? AS id, ? AS name, ? AS probability", stage.ID, stage.Name, stage.Probability)
	}
	return s.Add(") fs ON fs.id = r.stage_id")
}

func probabilityGroups(ctx context.Context, plan *query.Plan, stages []workflow.PipelineStage, source deals.ProbabilitySource, credited deals.Credited) ([]deals.ProbabilityGroup, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	columns := database.NewStatement("DATE_FORMAT(r.expected_close_date, '%Y-%m-01') AS month, " + chance(source) + " AS probability, COUNT(*), COALESCE(SUM(r.amount_base")
	if credited.Any() {
		addShare(columns.Add(" * "), credited)
	}
	s := addCreditedOnly(plan.Reading(columns.Add("), 0)"), chancesJoin(stages)), credited).Add(" GROUP BY month, probability ORDER BY month, probability")
	return database.Select(ctx, db, func(row database.Row) (found deals.ProbabilityGroup, err error) {
		var month string
		if err := row.Scan(&month, &found.Probability, &found.Count, &found.Amount); err != nil {
			return found, err
		}
		found.Month, err = time.Parse(time.DateOnly, month)
		return found, err
	}, s)
}

func probableDeals(ctx context.Context, plan *query.Plan, stages []workflow.PipelineStage, request *deals.ProbabilityRequest) ([]deals.ProbabilityDeal, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	expression := chance(request.Source)
	among := func(columns string) *database.Statement {
		s := plan.Reading(database.NewStatement(columns), chancesJoin(stages))
		if request.Range != nil {
			s.Add(" AND "+expression+" >= ? AND "+expression+" <= ?", request.Range[0], request.Range[1])
		}
		return addCreditedOnly(s, request.Credited)
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], among("COUNT(*)"))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	limit, offset := strconv.Itoa(request.Page.Size), strconv.Itoa((request.Page.Number-1)*request.Page.Size)
	found, err := database.Select(ctx, db, func(row database.Row) (found deals.ProbabilityDeal, err error) {
		var closing *clock.Day
		var amount *decimal.Decimal
		err = row.Scan(&found.ID, &found.Title, &amount, &found.Currency, &found.Probability, &found.StageName, &found.OwnerID, &found.OwnerName, &closing)
		found.Amount, found.ExpectedClose = amount, timeOf(closing)
		return found, err
	}, among("r.id, r.title, r.amount, r.currency, "+expression+", fs.name, r.owner_id, (SELECT fu.display_name FROM users fu WHERE fu.id = r.owner_id), r.expected_close_date").
		Add(" ORDER BY r.amount_base IS NULL, r.amount_base DESC, r.expected_close_date, r.id LIMIT "+limit+" OFFSET "+offset))
	return found, *total, err
}

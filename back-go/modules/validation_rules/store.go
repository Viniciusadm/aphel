package validation_rules

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

var rules = table.New[Rule]("validation_rules")

const inOrder = "position, created_at, id"

func selected(ctx context.Context, rest string, arguments ...any) ([]Rule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return selectedIn(ctx, db, rest, arguments...)
}

func selectedIn(ctx context.Context, q database.Querier, rest string, arguments ...any) ([]Rule, error) {
	found, err := rules.Select(ctx, q, rest, arguments...)
	for index := range found {
		rule := &found[index]
		if rule.Records != nil && rule.Minutes != nil {
			rule.Limit = &Limit{*rule.Records, *rule.Minutes}
		}
	}
	return found, err
}

func stored(ctx context.Context, recordType string) ([]Rule, error) {
	if recordType == "" {
		return selected(ctx, "ORDER BY record_type, "+inOrder)
	}
	return selected(ctx, "WHERE record_type = ? ORDER BY "+inOrder, recordType)
}

type activeKey string

type activeRules struct {
	loaded bool
	rules  []Rule
}

func activeOf(ctx context.Context, tx *database.Tx, recordType string) ([]Rule, error) {
	known := database.Attached(tx, activeKey(recordType), func() *activeRules { return &activeRules{} })
	if known.loaded {
		return known.rules, nil
	}
	found, err := selectedIn(ctx, tx, "WHERE record_type = ? AND is_active ORDER BY "+inOrder, recordType)
	if err == nil {
		known.loaded, known.rules = true, found
	}
	return found, err
}

func ruleByID(ctx context.Context, id string) (*Rule, error) {
	found, err := selected(ctx, "WHERE id = ?", id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

func keysLike(ctx context.Context, base string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT `key` FROM validation_rules WHERE `key` = ? OR LEFT(`key`, ?) = ?", base, len(base)+1, base+"_")
}

func place(ctx context.Context, tx *database.Tx, ids []string) error {
	var positions strings.Builder
	arguments := make([]any, 0, 2*len(ids))
	for position, id := range ids {
		fmt.Fprintf(&positions, " WHEN ? THEN %d", position)
		arguments = append(arguments, id)
	}
	_, err := database.Exec(ctx, tx, "UPDATE validation_rules SET position = CASE id"+positions.String()+" ELSE position END WHERE id IN ("+database.Marks(len(ids))+")",
		append(arguments, database.Arguments(ids)...)...)
	return err
}

func createdSince(ctx context.Context, tx *database.Tx, recordType, userID string, limits []time.Time) ([]int, error) {
	query := database.NewStatement("SELECT 0")
	for _, since := range limits {
		query.Add(", COALESCE(SUM(created_at >= ?), 0)", since)
	}
	query.Add(" FROM validation_rule_creations WHERE record_type = ? AND user_id = ?", recordType, userID)
	counts := make([]int, len(limits)+1)
	targets := make([]any, len(counts))
	for index := range counts {
		targets[index] = &counts[index]
	}
	_, err := database.SelectFirst(ctx, tx, func(row database.Row) (struct{}, error) { return struct{}{}, row.Scan(targets...) }, query)
	return counts[1:], err
}

func addCreation(ctx context.Context, tx *database.Tx, recordType, userID string, at, keptSince time.Time) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM validation_rule_creations WHERE record_type = ? AND user_id = ? AND created_at < ?", recordType, userID, keptSince); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO validation_rule_creations (record_type, user_id, created_at) VALUES (?, ?, ?)", recordType, userID, at)
	return err
}

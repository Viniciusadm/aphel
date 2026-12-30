package teaching

import (
	"context"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/aiknowledge"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
	"aphel/text"
)

const (
	usesRead     = 200
	longestTitle = 290
)

var (
	keptRules   = table.New[rule]("ai_knowledge_rules")
	keptChanges = table.New[ruleChange]("ai_knowledge_changes")
)

func activeRules(ctx context.Context) ([]rule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptRules.Select(ctx, db, "WHERE removed_at IS NULL ORDER BY created_at, id")
}

func newestRules(ctx context.Context) ([]rule, error) {
	rules, err := activeRules(ctx)
	slices.Reverse(rules)
	return rules, err
}

func packagedRules(ctx context.Context) ([]rule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptRules.Select(ctx, db, "WHERE package_key IS NOT NULL")
}

func writeRule(ctx context.Context, tx *database.Tx, id string, value *content, by *string, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE ai_knowledge_rules SET body = ?, scope_kind = ?, scope_id = ?, updated_by = ?, updated_at = ?, removed_at = NULL WHERE id = ?",
		value.Text, value.ScopeKind, value.ScopeID, by, at, id)
	return err
}

func removeRule(ctx context.Context, tx *database.Tx, id string, by *string, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE ai_knowledge_rules SET removed_at = ?, updated_by = ?, updated_at = ? WHERE id = ?", at, by, at, id)
	return err
}

func changesOf(ctx context.Context, rule string, limit int) ([]ruleChange, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if rule == "" {
		return keptChanges.Select(ctx, db, "ORDER BY created_at DESC, id DESC LIMIT ?", limit)
	}
	return keptChanges.Select(ctx, db, "WHERE rule_id = ? ORDER BY created_at DESC, id DESC LIMIT ?", rule, limit)
}

func noteRulesUsed(ctx context.Context, rules []rule) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	ids := make([]string, len(rules))
	for index := range rules {
		ids[index] = rules[index].ID
	}
	_, err = database.Run(ctx, db, database.NewStatement(
		"UPDATE ai_knowledge_rules SET used_count = used_count + 1, last_used_at = UTC_TIMESTAMP(6), updated_at = updated_at WHERE id IN ").AddList(ids))
	return err
}

func noteUses(ctx context.Context, subject change.Ref, task string, uses []aiknowledge.Use) error {
	if len(uses) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	statement := database.NewStatement("INSERT INTO ai_knowledge_uses (record_type, record_id, kind, item_id, title, task) VALUES ")
	for index, use := range uses {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?, ?, ?, ?)", subject.Type, subject.ID, use.Kind, use.ID, text.Truncate(use.Title, longestTitle), task)
	}
	_, err = database.Run(ctx, db, statement.Add(
		" ON DUPLICATE KEY UPDATE times = times + 1, title = VALUES(title), task = VALUES(task), last_used_at = UTC_TIMESTAMP(6)"))
	return err
}

type storedUse struct {
	aiknowledge.Use
	task   string
	times  int
	usedAt clock.Exact
}

func usesOf(ctx context.Context, subject change.Ref) ([]storedUse, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found storedUse, err error) {
		return found, row.Scan(&found.Kind, &found.ID, &found.Title, &found.task, &found.times, &found.usedAt)
	}, `SELECT kind, item_id, title, task, times, last_used_at FROM ai_knowledge_uses WHERE record_type = ? AND record_id = ?
		ORDER BY kind, last_used_at DESC LIMIT ?`, subject.Type, subject.ID, usesRead)
}

func forget(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM ai_knowledge_uses WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

func administratorsExcept(ctx context.Context, tx *database.Tx, by *string) ([]string, error) {
	found, err := database.All(ctx, tx, database.Value[string], "SELECT u.id FROM users u JOIN roles r ON r.id = u.role_id WHERE u.status = 'active' AND r.is_system = TRUE AND r.`key` = 'admin'")
	kept := []string{}
	for _, id := range found {
		if by == nil || id != *by {
			kept = append(kept, id)
		}
	}
	return kept, err
}

func namesOf(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	_, err = database.All(ctx, db, func(row database.Row) (id string, err error) {
		var name string
		err = row.Scan(&id, &name)
		names[id] = name
		return id, err
	}, "SELECT id, display_name FROM users WHERE id IN ("+database.Marks(len(ids))+")", database.Arguments(ids)...)
	return names, err
}

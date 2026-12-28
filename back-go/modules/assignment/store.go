package assignment

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/assignment"
	cleanup "aphel/contracts/reference_cleanup"
	"aphel/database"
	"aphel/httpapi"
	"aphel/tenant"
)

const selectRules = "SELECT r.id, r.`key`, r.name, r.description, r.record_type, r.strategy, r.is_active, r.routing_field, r.routes, r.routing_fallback, r.created_by, " +
	"r.created_at, r.updated_at, COALESCE(s.sequence, 0), s.last_user_id, s.last_assigned_at FROM assignment_rules r LEFT JOIN assignment_states s ON s.rule_id = r.id"

func scanRule(row database.Row) (*Rule, error) {
	var (
		rule     Rule
		field    *string
		routes   []byte
		fallback Fallback
	)
	if err := row.Scan(&rule.ID, &rule.Key, &rule.Name, &rule.Description, &rule.RecordType, &rule.Strategy, &rule.Active, &field, &routes, &fallback, &rule.CreatedBy,
		&rule.CreatedAt, &rule.UpdatedAt, &rule.Sequence, &rule.LastUserID, &rule.LastAt); err != nil {
		return nil, err
	}
	rule.Members = []Member{}
	if field == nil {
		return &rule, nil
	}
	rule.Routing = &Routing{Field: *field, Routes: []Route{}, Fallback: fallback}
	if routes == nil {
		return &rule, nil
	}
	return &rule, json.Unmarshal(routes, &rule.Routing.Routes)
}

func rulesFrom(ctx context.Context, q database.Querier, rest *database.Statement) ([]*Rule, error) {
	rules, err := database.Select(ctx, q, scanRule, database.NewStatement(selectRules).Append(rest))
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	ids, byID := make([]string, len(rules)), make(map[string]*Rule, len(rules))
	for index, rule := range rules {
		ids[index], byID[rule.ID] = rule.ID, rule
	}
	_, err = database.Select(ctx, q, func(row database.Row) (string, error) {
		var (
			rule   string
			member Member
		)
		err := row.Scan(&rule, &member.UserID, &member.Weight, &member.Away, &member.AwayFrom, &member.AwayUntil)
		if err == nil {
			byID[rule].Members = append(byID[rule].Members, member)
		}
		return rule, err
	}, database.NewStatement("SELECT rule_id, user_id, weight, is_away, away_from, away_until FROM assignment_members WHERE rule_id IN ").AddList(ids).Add(" ORDER BY rule_id, position"))
	return rules, err
}

func ruleByID(ctx context.Context, id string) (*Rule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return firstRule(ctx, db, database.NewStatement(" WHERE r.id = ?", id))
}

func firstRule(ctx context.Context, q database.Querier, rest *database.Statement) (*Rule, error) {
	found, err := rulesFrom(ctx, q, rest)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func lockedRule(ctx context.Context, tx *database.Tx, id string) (*Rule, error) {
	return firstRule(ctx, tx, database.NewStatement(" WHERE r.id = ? AND s.rule_id IS NOT NULL FOR UPDATE OF s", id))
}

func allRules(ctx context.Context) ([]*Rule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return rulesFrom(ctx, db, database.NewStatement(" ORDER BY r.created_at, r.id"))
}

type ruleQuery struct {
	RecordType *string `query:"record_type"`
	Active     *bool   `query:"active"`
}

func (q *ruleQuery) where() *database.Statement {
	s := database.NewStatement(" WHERE 1 = 1")
	if kind := trimmed(q.RecordType); kind != nil {
		s.Add(" AND r.record_type = ?", *kind)
	}
	if q.Active != nil {
		s.Add(" AND r.is_active = ?", *q.Active)
	}
	return s
}

func pageOfRules(ctx context.Context, wanted *ruleQuery, page httpapi.Page) ([]*Rule, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], database.NewStatement("SELECT COUNT(*) FROM assignment_rules r").Append(wanted.where()))
	if err != nil || *total == 0 {
		return nil, 0, err
	}
	found, err := activeFirst(ctx, db, wanted, page.Size, page.Offset())
	return found, *total, err
}

func activeFirst(ctx context.Context, q database.Querier, wanted *ruleQuery, limit, offset int) ([]*Rule, error) {
	return rulesFrom(ctx, q, wanted.where().Add(" ORDER BY r.name, r.id LIMIT ? OFFSET ?", limit, offset))
}

func activeRules(ctx context.Context, kind *string, limit int) ([]*Rule, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return activeFirst(ctx, db, &ruleQuery{RecordType: kind, Active: new(true)}, limit, 0)
}

func keyTaken(ctx context.Context, key, except string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[string], "SELECT id FROM assignment_rules WHERE `key` = ? AND id <> ? LIMIT 1", key, except)
	return found != nil, err
}

func (r *Rule) routingColumns() (field *string, routes any, fallback Fallback, err error) {
	if r.Routing == nil {
		return nil, nil, toMembers, nil
	}
	routes, err = database.JSON(r.Routing.Routes)
	return &r.Routing.Field, routes, r.Routing.Fallback, err
}

func (r *Rule) insert(ctx context.Context, tx *database.Tx) error {
	field, routes, fallback, err := r.routingColumns()
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "INSERT INTO assignment_rules (id, `key`, name, description, record_type, strategy, is_active, routing_field, routes, routing_fallback, created_by, created_at, updated_at) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		r.ID, r.Key, r.Name, r.Description, r.RecordType, string(r.Strategy), r.Active, field, routes, string(fallback), r.CreatedBy, r.CreatedAt, r.UpdatedAt); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "INSERT INTO assignment_states (rule_id, sequence) VALUES (?, 0)", r.ID); err != nil {
		return err
	}
	return r.insertMembers(ctx, tx)
}

func (r *Rule) insertMembers(ctx context.Context, tx *database.Tx) error {
	if len(r.Members) == 0 {
		return nil
	}
	s := database.NewStatement("INSERT INTO assignment_members (rule_id, user_id, position, weight, is_away, away_from, away_until) VALUES ")
	for position, member := range r.Members {
		if position > 0 {
			s.Add(", ")
		}
		s.Add("(?, ?, ?, ?, ?, ?, ?)", r.ID, member.UserID, position, member.Weight, member.Away, member.AwayFrom, member.AwayUntil)
	}
	_, err := database.Run(ctx, tx, s)
	return err
}

func (r *Rule) update(ctx context.Context, tx *database.Tx) error {
	field, routes, fallback, err := r.routingColumns()
	if err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "UPDATE assignment_rules SET `key` = ?, name = ?, description = ?, record_type = ?, strategy = ?, is_active = ?, routing_field = ?, routes = ?, routing_fallback = ?, updated_at = ? WHERE id = ?",
		r.Key, r.Name, r.Description, r.RecordType, string(r.Strategy), r.Active, field, routes, string(fallback), r.UpdatedAt, r.ID); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "DELETE FROM assignment_members WHERE rule_id = ?", r.ID); err != nil {
		return err
	}
	return r.insertMembers(ctx, tx)
}

func (r *Rule) remove(ctx context.Context, tx *database.Tx) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM assignment_rules WHERE id = ?", r.ID); err != nil {
		return err
	}
	return cleanup.Removed(ctx, tx, contract.Rule, r.ID)
}

func ruleNames(ctx context.Context, ids []string) (map[string]string, error) {
	return named(ctx, database.NewStatement("SELECT id, name FROM assignment_rules WHERE id IN ").AddList(ids))
}

func named(ctx context.Context, s *database.Statement) (map[string]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	_, err = database.Select(ctx, db, func(row database.Row) (string, error) {
		var id, name string
		err := row.Scan(&id, &name)
		names[id] = name
		return id, err
	}, s)
	return names, err
}

func countersIn(ctx context.Context, q database.Querier, rule string, users []string, lock string) (map[string]counter, error) {
	counters := map[string]counter{}
	_, err := database.Select(ctx, q, func(row database.Row) (string, error) {
		var (
			user  string
			known counter
		)
		err := row.Scan(&user, &known.sequence, &known.credit)
		counters[user] = known
		return user, err
	}, database.NewStatement("SELECT user_id, last_sequence, credit FROM assignment_counters WHERE rule_id = ? AND user_id IN ", rule).AddList(users).Add(lock))
	return counters, err
}

func countersOf(ctx context.Context, rule string, users []string) (map[string]counter, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return countersIn(ctx, db, rule, users, "")
}

func assignedBefore(ctx context.Context, tx *database.Tx, key string) (*person, error) {
	found, err := database.First(ctx, tx, func(row database.Row) (known person, err error) {
		return known, row.Scan(&known.id, &known.name)
	}, "SELECT a.user_id, u.display_name FROM assignment_assignments a JOIN users u ON u.id = a.user_id WHERE a.idempotency_key = ? FOR UPDATE OF a", key)
	return found, err
}

type assigned struct {
	rule       *Rule
	user       string
	candidates []candidate
	record     *change.Ref
	source     source
	key        *string
	at         time.Time
}

func (a *assigned) insert(ctx context.Context, tx *database.Tx) error {
	next := a.rule.Sequence + 1
	if _, err := database.Exec(ctx, tx, "UPDATE assignment_states SET sequence = ?, last_user_id = ?, last_assigned_at = ? WHERE rule_id = ?", next, a.user, a.at, a.rule.ID); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "INSERT INTO assignment_counters (rule_id, user_id, assigned, last_sequence, credit, last_assigned_at) VALUES (?, ?, 1, ?, 0, ?) "+
		"ON DUPLICATE KEY UPDATE assigned = assigned + 1, last_sequence = VALUES(last_sequence), last_assigned_at = VALUES(last_assigned_at)", a.rule.ID, a.user, next, a.at); err != nil {
		return err
	}
	if a.rule.Strategy == weighted {
		s := database.NewStatement("INSERT INTO assignment_counters (rule_id, user_id, credit) VALUES ")
		for index, known := range a.candidates {
			if index > 0 {
				s.Add(", ")
			}
			s.Add("(?, ?, ?)", a.rule.ID, known.user, known.credit)
		}
		if _, err := database.Run(ctx, tx, s.Add(" ON DUPLICATE KEY UPDATE credit = VALUES(credit)")); err != nil {
			return err
		}
	}
	var kind, id *string
	if a.record != nil {
		kind, id = &a.record.Type, &a.record.ID
	}
	_, err := database.Exec(ctx, tx, "INSERT INTO assignment_assignments (id, rule_id, user_id, record_type, record_id, source, idempotency_key, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		clock.NewID(), a.rule.ID, a.user, kind, id, string(a.source), a.key, a.at)
	return err
}

func scanPerson(row database.Row) (known person, err error) {
	return known, row.Scan(&known.id, &known.name, &known.active)
}

const selectPeople = "SELECT u.id, u.display_name, u.status = 'active' FROM users u"

func peopleByID(ctx context.Context, ids []string) (map[string]person, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	found, err := database.Select(ctx, db, scanPerson, database.NewStatement(selectPeople+" WHERE u.id IN ").AddList(ids))
	known := make(map[string]person, len(found))
	for _, user := range found {
		known[user.id] = user
	}
	return known, err
}

func teamPeople(ctx context.Context, team string) ([]person, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, scanPerson, selectPeople+" JOIN team_memberships tm ON tm.user_id = u.id WHERE tm.team_id = ? ORDER BY u.display_name, u.id", team)
}

func teamNames(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return named(ctx, database.NewStatement("SELECT id, name FROM teams WHERE id IN ").AddList(ids))
}

type entry struct {
	ID         string       `json:"id"`
	RuleID     string       `json:"rule_id"`
	RuleKey    string       `json:"rule_key"`
	RuleName   string       `json:"rule_name"`
	UserID     *string      `json:"user_id"`
	UserName   *string      `json:"user_name"`
	RecordType *string      `json:"record_type"`
	RecordID   *string      `json:"record_id"`
	Source     source       `json:"source"`
	CreatedAt  clock.Moment `json:"created_at"`
}

func pageOfEntries(ctx context.Context, wanted *entryQuery, page httpapi.Page) ([]entry, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	where := func(s *database.Statement) *database.Statement {
		s.Add(" WHERE 1 = 1")
		for _, filter := range []struct {
			column string
			value  *string
		}{{"rule_id", wanted.RuleID}, {"user_id", wanted.UserID}, {"record_type", wanted.RecordType}, {"source", (*string)(wanted.Source)}} {
			if filter.value != nil {
				s.Add(" AND a."+filter.column+" = ?", *filter.value)
			}
		}
		return s
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], where(database.NewStatement("SELECT COUNT(*) FROM assignment_assignments a")))
	if err != nil || *total == 0 {
		return nil, 0, err
	}
	found, err := database.Select(ctx, db, func(row database.Row) (known entry, err error) {
		return known, row.Scan(&known.ID, &known.RuleID, &known.RuleKey, &known.RuleName, &known.UserID, &known.UserName, &known.RecordType, &known.RecordID, &known.Source, &known.CreatedAt)
	}, where(database.NewStatement("SELECT a.id, a.rule_id, r.`key`, r.name, a.user_id, u.display_name, a.record_type, a.record_id, a.source, a.created_at "+
		"FROM assignment_assignments a JOIN assignment_rules r ON r.id = a.rule_id LEFT JOIN users u ON u.id = a.user_id")).
		Add(" ORDER BY a.created_at DESC, a.id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func readDirectory(ctx context.Context) (*directory, error) {
	emails, err := named(ctx, database.NewStatement("SELECT id, email FROM users"))
	if err != nil {
		return nil, err
	}
	known := &directory{userByEmail: make(map[string]string, len(emails)), emailByUser: emails, teamByName: map[string]string{}, nameByTeam: map[string]string{}}
	for id, email := range emails {
		known.userByEmail[folded(email)] = id
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	_, err = database.All(ctx, db, func(row database.Row) (string, error) {
		var id, name string
		err := row.Scan(&id, &name)
		known.nameByTeam[id] = name
		if _, repeated := known.teamByName[folded(name)]; !repeated {
			known.teamByName[folded(name)] = id
		}
		return id, err
	}, "SELECT id, name FROM teams ORDER BY created_at, id")
	return known, err
}

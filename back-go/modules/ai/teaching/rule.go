package teaching

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/aiknowledge"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/records"
	"aphel/tenant"
)

const (
	teach access.Permission = "ai_knowledge.teach"

	ruleKind    = "ai_knowledge.rule"
	ruleChanged = "ai_knowledge.rule_changed"

	created  = "created"
	updated  = "updated"
	removed  = "removed"
	restored = "restored"

	codeNoRule       = "ai_knowledge_rule_not_found"
	codeInvalid      = "ai_knowledge_invalid_rule"
	codeConfirm      = "ai_knowledge_confirm_scope"
	codeNoChange     = "ai_knowledge_change_not_found"
	codeChangedSince = "ai_knowledge_changed_since"

	shortestRule = 5
	longestRule  = 1_000
)

type content struct {
	Text      string `json:"text"`
	ScopeKind string `json:"scope_kind"`
	ScopeID   string `json:"scope_id"`
}

type rule struct {
	ID           string       `db:"id,key"`
	Text         string       `db:"body"`
	ScopeKind    string       `db:"scope_kind"`
	ScopeID      string       `db:"scope_id"`
	PackageKey   *string      `db:"package_key"`
	SourceType   *string      `db:"source_record_type"`
	SourceRecord *string      `db:"source_record_id"`
	CreatedBy    *string      `db:"created_by"`
	UpdatedBy    *string      `db:"updated_by"`
	Used         int64        `db:"used_count"`
	LastUsedAt   *clock.Exact `db:"last_used_at"`
	CreatedAt    clock.Exact  `db:"created_at"`
	UpdatedAt    clock.Exact  `db:"updated_at"`
	RemovedAt    *clock.Exact `db:"removed_at"`
}

func (r *rule) content() *content { return &content{r.Text, r.ScopeKind, r.ScopeID} }

type ruleChange struct {
	ID        string      `db:"id,key"`
	Rule      string      `db:"rule_id"`
	Action    string      `db:"action"`
	Before    *content    `db:"before_value"`
	After     *content    `db:"after_value"`
	ChangedBy *string     `db:"changed_by"`
	CreatedAt clock.Exact `db:"created_at"`
}

type ruleInput struct {
	_         payload.Strict
	Text      string  `json:"text"`
	ScopeKind string  `json:"scope_kind"`
	ScopeID   *string `json:"scope_id"`
	Type      *string `json:"record_type"`
	Record    *string `json:"record_id"`
	Confirmed bool    `json:"confirmed,default"`
}

type ruleAnswer struct {
	ID           string       `json:"id"`
	Text         string       `json:"text"`
	ScopeKind    string       `json:"scope_kind"`
	ScopeID      *string      `json:"scope_id"`
	ScopeLabel   string       `json:"scope_label"`
	ScopeMissing bool         `json:"scope_missing"`
	FromPackage  bool         `json:"from_package"`
	SourceType   *string      `json:"source_record_type"`
	SourceRecord *string      `json:"source_record_id"`
	CreatedBy    *string      `json:"created_by"`
	CreatedName  *string      `json:"created_by_name"`
	UpdatedName  *string      `json:"updated_by_name"`
	Used         int64        `json:"used_count"`
	LastUsedAt   *clock.Exact `json:"last_used_at"`
	CreatedAt    clock.Exact  `json:"created_at"`
	UpdatedAt    clock.Exact  `json:"updated_at"`
}

type contentAnswer struct {
	Text       string `json:"text"`
	ScopeLabel string `json:"scope_label"`
}

type changeAnswer struct {
	ID          string         `json:"id"`
	Rule        string         `json:"rule_id"`
	Action      string         `json:"action"`
	Before      *contentAnswer `json:"before"`
	After       *contentAnswer `json:"after"`
	ChangedName *string        `json:"changed_by_name"`
	CreatedAt   clock.Exact    `json:"created_at"`
	CanUndo     bool           `json:"can_undo"`
}

func noRule() error { return fault.New(fault.NotFound, codeNoRule, "the rule does not exist") }

func invalid(message, field, problem string) error {
	refused := fault.Field(message, field, problem)
	refused.Code = codeInvalid
	return refused
}

func ruleID(written string) (string, error) {
	if id, valid := clock.ParseID(strings.TrimSpace(written)); valid {
		return id, nil
	}
	return "", noRule()
}

func trimmed(text *string) string {
	if text == nil {
		return ""
	}
	return strings.TrimSpace(*text)
}

func (i *ruleInput) checked(places *places) (*content, error) {
	value := &content{Text: strings.TrimSpace(i.Text), ScopeKind: strings.TrimSpace(i.ScopeKind)}
	if length := len([]rune(value.Text)); length < shortestRule || length > longestRule {
		return nil, invalid("invalid rule", "text", fmt.Sprintf("write between %d and %d characters", shortestRule, longestRule))
	}
	if value.ScopeKind == aiknowledge.ScopeAll {
		if !i.Confirmed {
			return nil, fault.New(fault.Conflict, codeConfirm, "the rule applies to every AI task; confirm it")
		}
		return value, nil
	}
	value.ScopeID = trimmed(i.ScopeID)
	if places.find(value.ScopeKind, value.ScopeID) == nil {
		return nil, invalid("invalid rule", "scope_id", "choose where the rule applies")
	}
	return value, nil
}

func actor(ctx context.Context) (*string, error) {
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() {
		return nil, err
	}
	return &scope.UserID, nil
}

func shown(value *content) any {
	if value == nil {
		return nil
	}
	return value
}

func (c *ruleChange) record(ctx context.Context, tx *database.Tx, places *places) error {
	c.ID, c.CreatedAt = clock.NewID(), clock.ExactAt(clock.Now())
	if err := keptChanges.Insert(ctx, tx, c); err != nil {
		return err
	}
	recipients, err := administratorsExcept(ctx, tx, c.ChangedBy)
	if err != nil {
		return err
	}
	current := c.After
	if current == nil {
		current = c.Before
	}
	label, _ := places.describe(current.ScopeKind, current.ScopeID)
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: ruleKind, ID: c.Rule}, Type: ruleChanged,
		Payload: map[string]any{"action": c.Action, "text": current.Text, "scope": label, "recipients": recipients},
		Changes: []change.Field{{Field: "rule", Old: shown(c.Before), New: shown(c.After)}},
	})
}

func sourceOf(ctx context.Context, input *ruleInput) (kind, id *string) {
	if input.Type == nil || input.Record == nil {
		return nil, nil
	}
	subject, err := records.Accessible(ctx, *input.Type, *input.Record, records.Reading)
	if err != nil {
		return nil, nil
	}
	return &subject.Type, &subject.ID
}

func createRule(ctx context.Context, _ string, input *ruleInput) (*ruleAnswer, error) {
	places, err := knownPlaces(ctx)
	if err != nil {
		return nil, err
	}
	value, err := input.checked(places)
	if err != nil {
		return nil, err
	}
	by, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.ExactAt(clock.Now())
	taught := &rule{ID: clock.NewID(), Text: value.Text, ScopeKind: value.ScopeKind, ScopeID: value.ScopeID, CreatedBy: by, UpdatedBy: by, CreatedAt: now, UpdatedAt: now}
	taught.SourceType, taught.SourceRecord = sourceOf(ctx, input)
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := keptRules.Insert(ctx, tx, taught); err != nil {
			return err
		}
		return (&ruleChange{Rule: taught.ID, Action: created, After: value, ChangedBy: by}).record(ctx, tx, places)
	})
	if err != nil {
		return nil, err
	}
	return answerRule(ctx, places, taught)
}

func existing(ctx context.Context, written string) (*rule, error) {
	id, err := ruleID(written)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := keptRules.Find(ctx, db, id)
	if err == nil && (found == nil || found.RemovedAt != nil) {
		err = noRule()
	}
	return found, err
}

func updateRule(ctx context.Context, written string, input *ruleInput) (*ruleAnswer, error) {
	current, err := existing(ctx, written)
	if err != nil {
		return nil, err
	}
	places, err := knownPlaces(ctx)
	if err != nil {
		return nil, err
	}
	value, err := input.checked(places)
	if err != nil {
		return nil, err
	}
	if before := current.content(); *before != *value {
		if err := changeRule(ctx, places, &ruleChange{Rule: current.ID, Action: updated, Before: before, After: value}); err != nil {
			return nil, err
		}
		if current, err = existing(ctx, current.ID); err != nil {
			return nil, err
		}
	}
	return answerRule(ctx, places, current)
}

func changeRule(ctx context.Context, places *places, made *ruleChange) error {
	by, err := actor(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	made.ChangedBy = by
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if made.After == nil {
			err = removeRule(ctx, tx, made.Rule, by, clock.Now())
		} else {
			err = writeRule(ctx, tx, made.Rule, made.After, by, clock.Now())
		}
		if err != nil {
			return err
		}
		return made.record(ctx, tx, places)
	})
}

func forgetRule(ctx context.Context, written string) error {
	current, err := existing(ctx, written)
	if err != nil {
		return err
	}
	places, err := knownPlaces(ctx)
	if err != nil {
		return err
	}
	return changeRule(ctx, places, &ruleChange{Rule: current.ID, Action: removed, Before: current.content()})
}

func undoChange(ctx context.Context, written string) error {
	missing := fault.New(fault.NotFound, codeNoChange, "the change does not exist")
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return missing
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	made, err := keptChanges.Find(ctx, db, id)
	if err != nil {
		return err
	}
	if made == nil {
		return missing
	}
	latest, err := changesOf(ctx, made.Rule, 1)
	if err != nil {
		return err
	}
	if len(latest) == 0 || latest[0].ID != made.ID {
		return fault.New(fault.Conflict, codeChangedSince, "the rule changed after this; undo the latest change first")
	}
	places, err := knownPlaces(ctx)
	if err != nil {
		return err
	}
	return changeRule(ctx, places, &ruleChange{Rule: made.Rule, Action: restored, Before: made.After, After: made.Before})
}

func nameIn(names map[string]string, id *string) *string {
	if id == nil {
		return nil
	}
	if name, known := names[*id]; known {
		return &name
	}
	return nil
}

func answersOf(ctx context.Context, places *places, rules []rule) ([]ruleAnswer, error) {
	var people []string
	for index := range rules {
		for _, id := range []*string{rules[index].CreatedBy, rules[index].UpdatedBy} {
			if id != nil {
				people = append(people, *id)
			}
		}
	}
	names, err := namesOf(ctx, people)
	if err != nil {
		return nil, err
	}
	answers := make([]ruleAnswer, len(rules))
	for index := range rules {
		known := &rules[index]
		label, found := places.describe(known.ScopeKind, known.ScopeID)
		answers[index] = ruleAnswer{
			ID: known.ID, Text: known.Text, ScopeKind: known.ScopeKind, ScopeLabel: label, ScopeMissing: !found, FromPackage: known.PackageKey != nil,
			SourceType: known.SourceType, SourceRecord: known.SourceRecord, CreatedBy: known.CreatedBy, CreatedName: nameIn(names, known.CreatedBy),
			UpdatedName: nameIn(names, known.UpdatedBy), Used: known.Used, LastUsedAt: known.LastUsedAt, CreatedAt: known.CreatedAt, UpdatedAt: known.UpdatedAt,
		}
		if known.ScopeID != "" {
			answers[index].ScopeID = &known.ScopeID
		}
	}
	return answers, nil
}

func answerRule(ctx context.Context, places *places, known *rule) (*ruleAnswer, error) {
	answers, err := answersOf(ctx, places, []rule{*known})
	if err != nil {
		return nil, err
	}
	return &answers[0], nil
}

func listRules(ctx context.Context) ([]ruleAnswer, error) {
	places, err := knownPlaces(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := newestRules(ctx)
	if err != nil {
		return nil, err
	}
	return answersOf(ctx, places, rules)
}

func listChanges(ctx context.Context, written *string, limit int) ([]changeAnswer, error) {
	id := ""
	if written != nil {
		known, err := ruleID(*written)
		if err != nil {
			return nil, err
		}
		id = known
	}
	found, err := changesOf(ctx, id, limit)
	if err != nil {
		return nil, err
	}
	places, err := knownPlaces(ctx)
	if err != nil {
		return nil, err
	}
	var people []string
	for index := range found {
		if found[index].ChangedBy != nil {
			people = append(people, *found[index].ChangedBy)
		}
	}
	names, err := namesOf(ctx, people)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	answers := make([]changeAnswer, len(found))
	for index := range found {
		made := &found[index]
		answers[index] = changeAnswer{
			ID: made.ID, Rule: made.Rule, Action: made.Action, Before: places.answer(made.Before), After: places.answer(made.After),
			ChangedName: nameIn(names, made.ChangedBy), CreatedAt: made.CreatedAt, CanUndo: !seen[made.Rule],
		}
		seen[made.Rule] = true
	}
	return answers, nil
}

func (r *rule) unusedSince(old time.Time) bool {
	if r.LastUsedAt != nil {
		return r.LastUsedAt.Before(old)
	}
	return r.UpdatedAt.Before(old)
}

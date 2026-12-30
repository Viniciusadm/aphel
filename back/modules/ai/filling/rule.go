package filling

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/aifields"
	"aphel/contracts/party"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
	"aphel/record"
	"aphel/tenant"
)

const (
	ruleKind        = "ai_fields.rule"
	codeRule        = "ai_fields_invalid_rule"
	codeNoRule      = "ai_fields_rule_not_found"
	mostInstruction = 2_000
	nobody          = "00000000-0000-0000-0000-000000000000"
)

type Rule struct {
	Type         string
	Field        string
	Kind         aifields.Kind
	Instructions string
	Threshold    int
	Enabled      bool
	Customized   bool
	HasDefault   bool
}

type storedRule struct {
	ID           string  `db:"id,key"`
	Type         string  `db:"record_type"`
	Field        string  `db:"field_key"`
	Kind         string  `db:"kind"`
	Instructions *string `db:"instructions"`
	Threshold    int     `db:"threshold"`
	Enabled      bool    `db:"enabled"`
}

type ruleInput struct {
	_            payload.Strict
	Type         string  `json:"record_type"`
	Field        string  `json:"field_key"`
	Kind         string  `json:"kind"`
	Instructions *string `json:"instructions"`
	Threshold    uint8   `json:"threshold"`
	Enabled      bool    `json:"enabled"`
}

type ruleAnswer struct {
	Type         string        `json:"record_type"`
	TypeLabel    string        `json:"record_label"`
	Field        string        `json:"field_key"`
	Label        string        `json:"field_label"`
	Kind         aifields.Kind `json:"kind"`
	Instructions string        `json:"instructions"`
	Threshold    int           `json:"threshold"`
	Enabled      bool          `json:"enabled"`
	Customized   bool          `json:"customized"`
	HasDefault   bool          `json:"has_default"`
}

type fieldChoice struct {
	Key   string          `json:"key"`
	Label string          `json:"label"`
	Kinds []aifields.Kind `json:"kinds"`
}

type typeChoice struct {
	Type   string        `json:"record_type"`
	Label  string        `json:"label"`
	Fields []fieldChoice `json:"fields"`
}

func written(text *string) *string {
	if text == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*text)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func value(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func suggested(ctx context.Context, kind string) ([]Rule, error) {
	declared, err := module.Extensions[aifields.Default](ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var found []Rule
	for _, known := range declared {
		if (kind == "" || kind == known.Type) && registry.Find(known.Type) != nil {
			found = append(found, Rule{known.Type, known.Field, known.Kind, known.Instructions, known.Threshold, true, false, true})
		}
	}
	return found, nil
}

func rulesOf(ctx context.Context, kind string) ([]Rule, error) {
	found, err := suggested(ctx, kind)
	if err != nil {
		return nil, err
	}
	stored, err := storedRules(ctx, kind)
	if err != nil {
		return nil, err
	}
	for _, own := range stored {
		if !slices.Contains(aifields.Classify.Choices(), own.Kind) {
			continue
		}
		rule := Rule{own.Type, own.Field, aifields.Kind(own.Kind), value(own.Instructions), own.Threshold, own.Enabled, true, false}
		if position := slices.IndexFunc(found, func(known Rule) bool { return known.Type == own.Type && known.Field == own.Field }); position >= 0 {
			rule.HasDefault = true
			found[position] = rule
		} else {
			found = append(found, rule)
		}
	}
	slices.SortFunc(found, func(left, right Rule) int {
		return cmp.Or(cmp.Compare(left.Type, right.Type), cmp.Compare(left.Field, right.Field))
	})
	return found, nil
}

func enabledRules(ctx context.Context, kind string) ([]Rule, error) {
	found, err := rulesOf(ctx, kind)
	return slices.DeleteFunc(found, func(rule Rule) bool { return !rule.Enabled }), err
}

func ruleOf(ctx context.Context, kind, key string) (*Rule, error) {
	found, err := rulesOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	if position := slices.IndexFunc(found, func(rule Rule) bool { return rule.Field == key }); position >= 0 {
		return &found[position], nil
	}
	return nil, nil
}

func localeOf(ctx context.Context) string {
	profile, err := organization.Find(ctx)
	if err != nil {
		return "pt-BR"
	}
	return profile.Locale
}

func labelOf(known *fields.Resolved, locale string) string {
	return cmp.Or(known.Labels.In(locale), known.Label)
}

func fieldsOf(ctx context.Context, kind string) (*record.Entity, *fields.Set, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, nil, err
	}
	set, err := fields.Visible(ctx, entity)
	return entity, set, err
}

func identifiable(entity *record.Entity) bool {
	points, declared := party.PointsOf(entity)
	return declared && (len(points.Identifiers) > 0 || points.Fields(party.Email) != nil || points.Fields(party.Phone) != nil)
}

func waysToFill(registry *record.Registry, known *fields.Resolved) []aifields.Kind {
	if known.System != nil && known.System.OwnerManaged || known.Access == fields.Hidden {
		return nil
	}
	switch known.Type {
	case field.Select, field.Team:
		return []aifields.Kind{aifields.Classify}
	case field.Text, field.LongText, field.Number, field.Date, field.Email, field.Phone, field.URL:
		return []aifields.Kind{aifields.Extract}
	case field.Record:
		target := registry.Find(known.Config.Target)
		if target == nil {
			return nil
		}
		var ways []aifields.Kind
		if target.Title != "" {
			ways = append(ways, aifields.Classify)
		}
		if identifiable(target) {
			ways = append(ways, aifields.Identify)
		}
		return ways
	}
	return nil
}

func rulesShown(ctx context.Context) ([]ruleAnswer, error) {
	rules, err := rulesOf(ctx, "")
	if err != nil {
		return nil, err
	}
	labels, err := newLabels(ctx)
	if err != nil {
		return nil, err
	}
	shown := []ruleAnswer{}
	for _, rule := range rules {
		if labels.registry.Find(rule.Type) == nil {
			continue
		}
		label, err := labels.required(ctx, rule.Type, rule.Field)
		if err != nil {
			return nil, err
		}
		shown = append(shown, ruleAnswer{
			rule.Type, labels.entity(rule.Type), rule.Field, label, rule.Kind, rule.Instructions, rule.Threshold, rule.Enabled, rule.Customized, rule.HasDefault,
		})
	}
	return shown, nil
}

func choices(ctx context.Context) ([]typeChoice, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	locale := localeOf(ctx)
	found := []typeChoice{}
	for _, entity := range registry.All() {
		if entity.Title == "" || entity.Update == "" && !entity.Generic {
			continue
		}
		set, err := fields.Visible(ctx, entity)
		if err != nil {
			continue
		}
		offered := typeChoice{Type: entity.Type, Label: entity.Plural(locale)}
		for index := range set.Fields {
			known := &set.Fields[index]
			if ways := waysToFill(registry, known); known.Usable() && ways != nil {
				offered.Fields = append(offered.Fields, fieldChoice{known.Key, labelOf(known, locale), ways})
			}
		}
		if offered.Fields != nil {
			found = append(found, offered)
		}
	}
	slices.SortStableFunc(found, func(left, right typeChoice) int { return cmp.Compare(left.Label, right.Label) })
	return found, nil
}

func refused(code, message, key, problem string) error {
	failure := fault.Fields(message, fault.Violation{Field: key, Message: problem})
	failure.Code = code
	return failure
}

func refusedRule(key, problem string) error {
	return refused(codeRule, "invalid AI field rule", key, problem)
}

func (r *ruleInput) check(registry *record.Registry, set *fields.Set) error {
	if !slices.Contains(aifields.Classify.Choices(), r.Kind) {
		return refusedRule("kind", "use classify, extract or identify")
	}
	known := set.Active(r.Field)
	switch {
	case known == nil:
		return refusedRule("field_key", "choose a field of this record type")
	case !slices.Contains(waysToFill(registry, known), aifields.Kind(r.Kind)):
		return refusedRule("kind", "this field cannot be filled this way; choose one of the ways offered for it")
	case r.Threshold > 100:
		return refusedRule("threshold", "use a confidence between 0 and 100")
	case r.Instructions != nil && len([]rune(*r.Instructions)) > mostInstruction:
		return refusedRule("instructions", fmt.Sprintf("write at most %d characters", mostInstruction))
	}
	return nil
}

func (r *Rule) snapshot() any {
	if r == nil {
		return nil
	}
	return map[string]any{"kind": r.Kind, "instructions": r.Instructions, "threshold": r.Threshold, "enabled": r.Enabled}
}

func announceRule(ctx context.Context, tx *database.Tx, event, kind, key string, before, after *Rule) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: ruleKind, ID: nobody}, Type: event, Payload: map[string]any{"record_type": kind, "field_key": key},
		Changes: []change.Field{{Field: kind + "." + key, Old: before.snapshot(), New: after.snapshot()}},
	})
}

func saveRule(ctx context.Context, input *ruleInput) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	if registry.Find(input.Type) == nil {
		return refusedRule("record_type", "choose a record type that exists")
	}
	_, set, err := fieldsOf(ctx, input.Type)
	if err != nil {
		return err
	}
	if err := input.check(registry, set); err != nil {
		return err
	}
	before, err := ruleOf(ctx, input.Type, input.Field)
	if err != nil {
		return err
	}
	stored := input.stored(clock.NewID())
	after := &Rule{input.Type, input.Field, aifields.Kind(input.Kind), value(stored.Instructions), stored.Threshold, input.Enabled, true, before != nil && before.HasDefault}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := keepRule(ctx, tx, stored); err != nil {
			return err
		}
		return announceRule(ctx, tx, "ai_fields.rule_saved", input.Type, input.Field, before, after)
	})
}

func (r *ruleInput) stored(id string) *storedRule {
	return &storedRule{id, r.Type, r.Field, r.Kind, written(r.Instructions), int(r.Threshold), r.Enabled}
}

func resetRule(ctx context.Context, kind, key string) error {
	before, err := ruleOf(ctx, kind, key)
	if err != nil {
		return err
	}
	offered, err := suggested(ctx, kind)
	if err != nil {
		return err
	}
	var after *Rule
	if position := slices.IndexFunc(offered, func(rule Rule) bool { return rule.Field == key }); position >= 0 {
		after = &offered[position]
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		removed, err := removeRule(ctx, tx, kind, key)
		if err != nil {
			return err
		}
		if !removed {
			return fault.New(fault.NotFound, codeNoRule, "this field has no custom AI rule")
		}
		return announceRule(ctx, tx, "ai_fields.rule_reset", kind, key, before, after)
	})
}

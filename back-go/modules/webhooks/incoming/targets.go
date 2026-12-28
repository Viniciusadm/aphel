package incoming

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"aphel/access"
	"aphel/contracts/assignment"
	"aphel/contracts/webhooks"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	mostActions = 10
	mostMapped  = 60
	ownerField  = "owner_id"
)

type mappable struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"field_type"`
	Custom   bool   `json:"is_custom"`
	Required bool   `json:"is_required"`
	Unique   bool   `json:"is_unique"`
}

type target struct {
	Action     webhooks.ActionKind `json:"type"`
	RecordType string              `json:"record_type"`
	Fields     []mappable          `json:"fields"`
}

func allows(scope *access.Scope, entity *record.Entity, action string) bool {
	permission := entity.Action(action)
	return permission != "" && scope.Has(permission)
}

func creatable(scope *access.Scope, entity *record.Entity) bool {
	return entity != nil && records.Changeable(entity) && allows(scope, entity, "create")
}

func changeable(scope *access.Scope, entity *record.Entity) bool {
	return allows(scope, entity, "read") && allows(scope, entity, "update")
}

func editable(set *fields.Set, key string) *fields.Resolved {
	if known := set.Active(key); known != nil && known.Access == fields.Editable {
		return known
	}
	return nil
}

func matching(set *fields.Set, key string) bool {
	known := editable(set, key)
	return known != nil && known.Filterable() && known.Unique
}

func targets(ctx context.Context) ([]target, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.SettingsManage); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	found := []target{}
	for _, entity := range registry.All() {
		if !creatable(scope, entity) {
			continue
		}
		set, err := fields.VisibleTo(ctx, scope, entity)
		if err != nil {
			return nil, err
		}
		shown := []mappable{}
		for index := range set.Fields {
			if known := &set.Fields[index]; editable(set, known.Key) == known {
				shown = append(shown, mappable{known.Key, known.Label, known.TypeName(), known.Custom(), known.Required, known.Unique})
			}
		}
		found = append(found, target{webhooks.CreateRecord, entity.Type, shown})
		if changeable(scope, entity) {
			found = append(found, target{webhooks.UpsertRecord, entity.Type, shown})
		}
	}
	slices.SortFunc(found, func(left, right target) int {
		return cmp.Or(cmp.Compare(left.RecordType, right.RecordType), cmp.Compare(left.Action, right.Action))
	})
	return found, nil
}

type checking struct {
	scope    *access.Scope
	registry *record.Registry
	problems *fault.Problems
}

func checkActions(ctx context.Context, written []any, problems *fault.Problems) ([]webhooks.WebhookAction, error) {
	if len(written) > mostActions {
		problems.Check("actions", fmt.Sprintf("must have at most %d actions", mostActions))
		return []webhooks.WebhookAction{}, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	check := &checking{scope, registry, problems}
	actions := []webhooks.WebhookAction{}
	for index, content := range written {
		at := fmt.Sprintf("actions.%d", index)
		var action webhooks.WebhookAction
		if err := payload.Convert(content, &action); err != nil {
			problems.Check(at, "invalid action: "+err.Error())
			continue
		}
		if action.Fields == nil {
			action.Fields = map[string]any{}
		}
		if err := check.action(ctx, at, index, &action); err != nil {
			return nil, err
		}
		actions = append(actions, action)
	}
	return actions, nil
}

func (c *checking) action(ctx context.Context, at string, index int, action *webhooks.WebhookAction) error {
	entity := c.registry.Find(action.RecordType)
	if !creatable(c.scope, entity) {
		c.problems.Check(at+".record_type", "must be an enabled writable entity")
		return nil
	}
	set, err := fields.VisibleTo(ctx, c.scope, entity)
	if err != nil {
		return err
	}
	if len(action.Fields) > mostMapped {
		c.problems.Check(at+".fields", fmt.Sprintf("must map at most %d fields", mostMapped))
	}
	for _, key := range slices.Sorted(maps.Keys(action.Fields)) {
		c.mapping(set, at+".fields."+key, index, key, action.Fields[key])
	}
	c.match(entity, set, at, action)
	if action.AssignmentRuleID == nil {
		return nil
	}
	usable, err := ruleUsable(ctx, *action.AssignmentRuleID, entity.Type)
	if err == nil && !usable {
		c.problems.Check(at+".assignment_rule_id", "must be an active assignment rule for this entity")
	}
	return err
}

func (c *checking) mapping(set *fields.Set, at string, index int, key string, written any) {
	if editable(set, key) == nil {
		c.problems.Check(at, "must be an editable entity field")
	}
	parsed, err := parseExpression(written)
	if err != nil {
		c.problems.Check(at, err.Error())
		return
	}
	for _, reference := range parsed.paths() {
		if problem := reference.problem(index); problem != "" {
			c.problems.Check(at, problem)
		}
	}
}

func (c *checking) match(entity *record.Entity, set *fields.Set, at string, action *webhooks.WebhookAction) {
	if action.Type != webhooks.UpsertRecord {
		if action.MatchField != nil {
			c.problems.Check(at+".match_field", "is only allowed for upsert_record")
		}
		return
	}
	for _, permission := range []string{"read", "update"} {
		if !allows(c.scope, entity, permission) {
			c.problems.Check(at+".record_type", "requires "+permission+" permission")
		}
	}
	mapped := false
	if action.MatchField != nil {
		_, mapped = action.Fields[*action.MatchField]
	}
	if !mapped || !matching(set, *action.MatchField) {
		c.problems.Check(at+".match_field", "must be a mapped editable unique field")
	}
}

func ruleUsable(ctx context.Context, rule, recordType string) (bool, error) {
	selector, err := assignment.SelectorOf(ctx)
	if err != nil || selector == nil {
		return false, err
	}
	return selector.Usable(ctx, rule, recordType)
}

package assignment

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/assignment"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/native"
	"aphel/record"
	"aphel/records"
)

const (
	usualField     = "owner_id"
	pluginPrefix   = "plugin:"
	longestKey     = 120
	invalidRequest = "invalid lead distribution request"
)

func configuredField(config map[string]any) string {
	if written := automation.Text(config, "field"); written != "" {
		return written
	}
	return usualField
}

func configuredRule(config map[string]any) (string, error) {
	if written := automation.Text(config, "rule_id"); written != "" {
		return written, nil
	}
	return "", fault.New(fault.Validation, "", "rule_id is required")
}

func output(config map[string]any, done *outcome) any {
	shown := map[string]any{
		"rule_id": automation.Text(config, "rule_id"), "field": configuredField(config), "user_id": done.user(), "user_name": nil, "team_id": done.team,
		"selection": done.Kind, "route_index": done.Route, "reused": done.reused,
	}
	if done.recipient != nil {
		shown["user_name"] = done.recipient.Name
	}
	return shown
}

var assignByRule = &automation.Action{
	Key: "assign_by_rule", Label: "Distribuir pela regra",
	Description: "Assigns the record to the next user of a lead distribution rule (round robin, weighted, least loaded or routed by a field), skipping away and inactive users; `field` is the user field to set (default `owner_id`)",
	Config: map[string]any{
		"type": "object", "required": []string{"rule_id"}, "additionalProperties": false,
		"properties": map[string]any{
			"rule_id": map[string]any{"type": "string", "format": "uuid", "x-reference": contract.Rule},
			"field":   map[string]any{"type": "string", "default": usualField, "x-field-types": []string{"user"}},
		},
	},
	Supports: func(entity *record.Entity) bool {
		return automation.Automatable(entity) && (entity.Custom != nil || entity.OwnerColumn != "")
	},
	Permissions: func(entity *record.Entity, _ map[string]any) []access.Permission {
		return []access.Permission{entity.Update}
	},
	RetrySafe: func(map[string]any) bool { return true },
	Check:     checkAction,
	Describe: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		id, err := configuredRule(config)
		if err != nil {
			return nil, err
		}
		rule, err := find(ctx, id)
		if err != nil {
			return nil, err
		}
		next, err := rule.simulate(ctx, flatten(step.Data), 1, clock.Now())
		if err != nil {
			return nil, err
		}
		previewed := &outcome{selection: next.selection}
		if len(next.Recipients) > 0 {
			previewed.recipient = &next.Recipients[0].recipient
		}
		return output(config, previewed), nil
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		id, err := configuredRule(config)
		if err != nil {
			return nil, err
		}
		write, err := updating(ctx, step.Record)
		if err != nil {
			return nil, err
		}
		done, err := (&request{
			rule: id, kind: step.Record.Type, record: &step.Record, values: flatten(step.Data), source: fromAutomation,
			key: new(fmt.Sprintf("automation:%s:%s", step.RunID, step.ID)), ownerField: configuredField(config), write: write,
		}).run(ctx)
		if err != nil {
			return nil, err
		}
		switch done.skipped {
		case "":
			return output(config, done), nil
		case ruleInactive:
			return nil, fault.New(fault.Validation, "assignment_rule_inactive", "the lead distribution rule is not active")
		case noMember:
			return nil, fault.New(fault.Validation, "assignment_no_eligible_member", "no member of the lead distribution rule is available")
		}
		return map[string]any{"rule_id": id, "user_id": nil, "skipped": done.skipped}, nil
	},
}

func checkAction(ctx context.Context, validation *automation.Validation, config map[string]any) error {
	known := len(validation.Problems)
	validation.OnlyKeys(config, "rule_id", "field")
	if len(validation.Problems) > known {
		return nil
	}
	name := configuredField(config)
	switch found := validation.Fields.Find(name); {
	case found == nil && name == usualField:
		validation.Problem("", "this record type has no owner")
	case found == nil:
		validation.Problem("field", "is not a field of this record type")
	case name != usualField && found.Definition.Type != field.User:
		validation.Problem("field", "must be a user field")
	}
	id := automation.Text(config, "rule_id")
	if id == "" {
		validation.Problem("rule_id", required)
		return nil
	}
	switch rule, err := find(ctx, id); {
	case fault.Is(err, codeNotFound):
		validation.Problem("rule_id", "was not found")
	case err != nil:
		return err
	case rule.RecordType != validation.Entity.Type:
		validation.Problem("rule_id", fmt.Sprintf("distributes %s records, not %s", rule.RecordType, validation.Entity.Type))
	case !rule.Active:
		validation.Problem("rule_id", "is not active")
	}
	return nil
}

type assignInput struct {
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	Rule       *string `json:"rule"`
	Key        *string `json:"idempotency_key"`
}

var assignRecord = module.Handle(module.Operation[assignInput, map[string]any]{Key: "assignment.assign"}, module.Spec{
	Effect: module.Writes, Durable: true,
	Description: "Pick the next owner of a record with a lead distribution rule and set its owner_id (needs update access to the record): { record_type, record_id, rule? (rule id; optional when exactly one active rule distributes the type), idempotency_key? } -> { rule_id, user_id, user_name, selection, route_index, reused, skipped }",
}, assignFromPlugin)

func (i *assignInput) key() (*string, error) {
	if i.Key == nil {
		return nil, nil
	}
	written := strings.TrimSpace(*i.Key)
	if written == "" || utf8.RuneCountInString(written) > longestKey {
		return nil, fault.Field(invalidRequest, "idempotency_key", "must have between 1 and 120 characters")
	}
	return new(pluginPrefix + written), nil
}

func onlyRule(ctx context.Context, kind string) (string, error) {
	if err := requireRead(ctx); err != nil {
		return "", err
	}
	rules, err := activeRules(ctx, &kind, 2)
	switch {
	case err != nil:
		return "", err
	case len(rules) == 0:
		return "", fault.Field(invalidRequest, "rule", "no active rule distributes this record type")
	case len(rules) > 1:
		return "", fault.Field(invalidRequest, "rule", "is required when more than one active rule distributes this record type")
	}
	return rules[0].ID, nil
}

func assignFromPlugin(ctx context.Context, input assignInput) (map[string]any, error) {
	kind := strings.TrimSpace(input.RecordType)
	id, valid := clock.ParseID(strings.TrimSpace(input.RecordID))
	if !valid {
		return nil, fault.Field(invalidRequest, "record_id", "must be a valid id")
	}
	key, err := input.key()
	if err != nil {
		return nil, err
	}
	entity, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	loaded, err := records.Load(ctx, entity, id)
	if err != nil {
		return nil, err
	}
	if loaded == nil {
		return nil, fault.New(fault.NotFound, "record_not_found", "record not found")
	}
	rule := ""
	if input.Rule != nil {
		rule = *input.Rule
	} else if rule, err = onlyRule(ctx, kind); err != nil {
		return nil, err
	}
	subject := change.Ref{Type: kind, ID: id}
	write, err := updating(ctx, subject)
	if err != nil {
		return nil, err
	}
	done, err := (&request{rule: rule, kind: kind, record: &subject, values: flatten(loaded), source: fromPlugin, key: key, ownerField: usualField, write: write}).run(ctx)
	if err != nil {
		return nil, err
	}
	answer := map[string]any{"rule_id": rule, "user_id": done.user(), "skipped": nil}
	if done.skipped != "" {
		answer["skipped"] = done.skipped
		return answer, nil
	}
	answer["team_id"], answer["selection"], answer["route_index"], answer["reused"] = done.team, done.Kind, done.Route, done.reused
	if done.recipient != nil {
		answer["user_name"] = done.recipient.Name
	}
	return answer, nil
}

package approvals

import (
	"context"
	"encoding/json"

	"aphel/access"
	"aphel/contracts/approvals"
	"aphel/contracts/automation"
	"aphel/contracts/configuration"
	"aphel/record"
)

const policyKeyOption = "policy_key"

func textOption() map[string]any { return map[string]any{"type": "string"} }

func trigger(event, label, description string) *automation.Trigger {
	declared := automation.OnRecordEvent(event, label, description, automation.Automatable)
	declared.Options = map[string]any{"type": "object", "properties": map[string]any{policyKeyOption: textOption()}, "additionalProperties": false}
	declared.Accepts = func(spec *automation.TriggerSpec, candidate *automation.Candidate) bool {
		wanted := spec.Text(policyKeyOption)
		if wanted == "" {
			return true
		}
		var told struct {
			PolicyKey any `json:"policy_key"`
		}
		return json.Unmarshal(candidate.Moment.Payload, &told) == nil && told.PolicyKey == wanted
	}
	return declared
}

var triggers = []any{
	trigger(eventRequested, "Aprovação solicitada", "An approval was requested for the record; `policy_key` narrows the policy"),
	trigger(approvals.EventApproved, "Aprovação concedida", "Every step of an approval request of the record was approved; `policy_key` narrows the policy"),
	trigger(approvals.EventRejected, "Aprovação rejeitada", "An approval request of the record was rejected; `policy_key` narrows the policy"),
	trigger(approvals.EventCancelled, "Aprovação cancelada", "An approval request of the record was cancelled; `policy_key` narrows the policy"),
}

var requestApproval = &automation.Action{
	Key: "request_approval", Label: "Solicitar aprovação",
	Description: "Requests the approval of an on-demand approval policy (by `policy_key`) for the record; nothing happens when the policy condition does not match or a request is already open",
	Config: map[string]any{
		"type": "object", "properties": map[string]any{policyKeyOption: textOption(), "comment": textOption()},
		"required": []string{policyKeyOption}, "additionalProperties": false,
	},
	Supports:  automation.Automatable,
	RetrySafe: func(map[string]any) bool { return true },
	Permissions: func(entity *record.Entity, _ map[string]any) []access.Permission {
		return []access.Permission{entity.Update}
	},
	Check: func(_ context.Context, validation *automation.Validation, config map[string]any) error {
		validation.OnlyKeys(config, policyKeyOption, "comment")
		if !configuration.ValidKey(automation.Text(config, policyKeyOption)) {
			validation.Problem(policyKeyOption, "must be the key of an on-demand approval policy")
		}
		if _, text := config["comment"].(string); !text && config["comment"] != nil {
			validation.Problem("comment", "must be a text")
		}
		return nil
	},
	Describe: func(_ context.Context, _ *automation.Step, config map[string]any) (any, error) {
		var key *string
		if written := automation.Text(config, policyKeyOption); written != "" {
			key = &written
		}
		return map[string]any{policyKeyOption: key}, nil
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		key := automation.Text(config, policyKeyOption)
		asked := &submission{RecordType: step.Record.Type, RecordID: step.Record.ID, Moment: string(approvals.OnDemand), PolicyKey: &key}
		if comment, given := config["comment"].(string); given {
			asked.Comment = &comment
		}
		made, err := submitRequest(ctx, asked)
		if err != nil {
			return nil, err
		}
		ids := make([]string, len(made.Requests))
		for index := range made.Requests {
			ids[index] = made.Requests[index].ID
		}
		return map[string]any{policyKeyOption: key, "outcome": made.Outcome, "request_ids": ids}, nil
	},
}

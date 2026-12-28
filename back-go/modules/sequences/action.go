package sequences

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/sequences"
	"aphel/fault"
	"aphel/record"
)

const (
	recordOwner      = "record_owner"
	automationAuthor = "automation_author"
)

var skippable = []string{codeAlreadyEnrolled, codeWithoutEmail, codeObjected, codeWithoutMailbox, codeInactive, codeEmpty}

var enrollAction = &automation.Action{
	Key: "enroll_in_sequence", Label: "Inscrever em sequência",
	Description: "Enrolls the contact in a sequence; e-mails go out from the mailbox of the record owner (default) or of the automation author",
	Config: map[string]any{
		"type": "object", "required": []string{"sequence_id"}, "additionalProperties": false,
		"properties": map[string]any{
			"sequence_id": map[string]any{"type": "string", "format": "uuid"},
			"sender":      map[string]any{"type": "string", "enum": []string{recordOwner, automationAuthor}},
		},
	},
	Supports: func(entity *record.Entity) bool { return entity.Type == crm.Contact },
	Permissions: func(entity *record.Entity, _ map[string]any) []access.Permission {
		return []access.Permission{crm.EnrollSequences, entity.Read}
	},
	RetrySafe: func(map[string]any) bool { return true },
	Check: func(_ context.Context, validation *automation.Validation, config map[string]any) error {
		validation.OnlyKeys(config, "sequence_id", "sender")
		if _, valid := clock.ParseID(automation.Text(config, "sequence_id")); !valid {
			validation.Problem("sequence_id", "must be a sequence id")
		}
		if sender, given := config["sender"]; given && sender != nil && sender != recordOwner && sender != automationAuthor {
			validation.Problem("sender", "must be record_owner or automation_author")
		}
		return nil
	},
	Describe: func(_ context.Context, step *automation.Step, config map[string]any) (any, error) {
		return map[string]any{"sequence_id": config["sequence_id"], "owner_id": step.Value("owner_id")}, nil
	},
	Execute: enrollFromAutomation,
}

func enrollFromAutomation(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
	wanted := &sequences.Enroll{SequenceID: automation.Text(config, "sequence_id"), ContactID: step.Record.ID, Source: sequences.Automation}
	if owner, owned := step.Value("owner_id").(string); owned && config["sender"] != automationAuthor {
		wanted.EnrollAs = &owner
	}
	made, err := enroll(ctx, wanted)
	if err != nil {
		if code := fault.From(err).Code; slices.Contains(skippable, code) {
			return map[string]any{"enrolled": false, "sequence_id": wanted.SequenceID, "reason": code}, nil
		}
		return nil, err
	}
	return map[string]any{"enrolled": true, "sequence_id": wanted.SequenceID, "enrollment_id": made.ID}, nil
}

package sequences

import (
	"context"

	"aphel/contracts/sequences"
	"aphel/module"
)

type listInput struct {
	listQuery
	module.Window
}

type listPage struct {
	Data  []sequence `json:"data"`
	Total int        `json:"total"`
}

type enrollInput struct {
	SequenceID string  `json:"sequence_id"`
	ContactID  string  `json:"contact_id"`
	RecordType *string `json:"record_type"`
	MailboxID  *string `json:"mailbox_id"`
}

type enrollmentInput struct {
	ID string `json:"id"`
}

func moving(key, description string, move func(context.Context, string) (*enrollment, error)) any {
	return module.Handle(module.Operation[enrollmentInput, *enrollment]{Key: key}, module.Spec{Description: description, Effect: module.Writes, Durable: true},
		func(ctx context.Context, input enrollmentInput) (*enrollment, error) { return move(ctx, input.ID) })
}

var operations = []any{
	module.Handle(module.Operation[listInput, listPage]{Key: "sequences.list"}, module.Spec{
		Description: "Sequences with their steps and enrollment counts: { active?, search?, page?, per_page? } -> { data, total }", Effect: module.Reads,
	}, func(ctx context.Context, input listInput) (listPage, error) {
		offset, limit := input.Bounds()
		total, found, err := list(ctx, &input.listQuery, offset, limit)
		return listPage{append([]sequence{}, found...), total}, err
	}),
	module.Handle(module.Operation[enrollInput, *enrollment]{Key: "sequences.enroll"}, module.Spec{
		Description: "Enroll a contact in a sequence: { sequence_id, contact_id, mailbox_id? }", Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, input enrollInput) (*enrollment, error) {
		return enroll(ctx, &sequences.Enroll{
			SequenceID: input.SequenceID, ContactID: input.ContactID, RecordType: input.RecordType, MailboxID: input.MailboxID, Source: sequences.Manual,
		})
	}),
	moving("sequences.pause", "Pause an active enrollment: { id }", pause),
	moving("sequences.resume", "Resume a paused enrollment: { id }", resume),
	moving("sequences.exit", "Remove a contact from a sequence (ends a live enrollment): { id }", leave),
}

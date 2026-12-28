package email

import (
	"context"

	contract "aphel/contracts/email"
	"aphel/database"
	"aphel/module"
)

type LinkRequest struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type LinkInput struct {
	ThreadID   string `json:"thread_id"`
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type Unlinked struct {
	Unlinked bool `json:"unlinked"`
}

var operations = []any{
	module.Handle(module.Operation[contract.Send, *Message]{Key: "email.send"}, module.Spec{Effect: module.Writes, Durable: true, Description: sendDescription},
		func(ctx context.Context, command contract.Send) (*Message, error) { return send(ctx, &command) }),
	module.Handle(module.Operation[LinkInput, *Detail]{Key: "email.link"}, module.Spec{
		Effect: module.Writes, Durable: true, Description: "Link an e-mail conversation to a record by hand: { thread_id, record_type, record_id }",
	}, func(ctx context.Context, input LinkInput) (*Detail, error) {
		return addLink(ctx, input.ThreadID, input.RecordType, input.RecordID)
	}),
	module.Handle(module.Operation[LinkInput, Unlinked]{Key: "email.unlink"}, module.Spec{
		Effect: module.Writes, Durable: true, Description: "Remove the link between an e-mail conversation and a record: { thread_id, record_type, record_id }",
	}, func(ctx context.Context, input LinkInput) (Unlinked, error) {
		return Unlinked{true}, removeLink(ctx, input.ThreadID, input.RecordType, input.RecordID)
	}),
}

type sender struct{}

func (sender) Send(ctx context.Context, command *contract.Send) (*contract.Sent, error) {
	message, err := send(ctx, command)
	if err != nil {
		return nil, err
	}
	return &contract.Sent{EmailID: message.ID, ThreadID: message.ThreadID, MailboxID: message.mailboxID}, nil
}

func (sender) Preview(ctx context.Context, wanted *contract.Preview) (*contract.Rendered, error) {
	return preview(ctx, wanted)
}

func (sender) Enqueue(ctx context.Context, tx *database.Tx, command *contract.Send) (string, error) {
	return enqueue(ctx, tx, command)
}

type reader struct{}

func (reader) TemplateKeys(ctx context.Context) (map[string]string, error) { return templateKeys(ctx) }

func (reader) TemplateIDs(ctx context.Context, tx *database.Tx) (map[string]string, error) {
	return templateIDs(ctx, tx)
}

func (reader) ObjectionHash(ctx context.Context, id string) (*string, error) {
	found, err := findObjection(ctx, id)
	if err != nil || found == nil {
		return nil, err
	}
	return &found.Hash, nil
}

func (reader) HasObjection(ctx context.Context, addressHash string) (bool, error) {
	return anyObjection(ctx, []string{addressHash})
}

func (reader) SendableMailbox(ctx context.Context, ownerID string, id *string) (*string, error) {
	return sendableMailbox(ctx, ownerID, id)
}

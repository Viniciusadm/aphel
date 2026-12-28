package messaging

import (
	"cmp"
	"context"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/agents"
	"aphel/contracts/messaging"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/payload"
	"aphel/records"
)

type replyInput struct {
	ConversationID string `json:"conversation_id"`
	ReplyRequest
}

type recordReplyInput struct {
	_          payload.Strict
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	Body       string  `json:"body"`
	FileID     *string `json:"file_id"`
	FileName   *string `json:"file_name"`
}

type recordInput struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type sendInput struct {
	_         payload.Strict
	ChannelID *string            `json:"channel_id"`
	Phone     *string            `json:"phone"`
	UserID    *string            `json:"user_id"`
	Record    *recordInput       `json:"record"`
	About     *recordInput       `json:"about"`
	Body      string             `json:"body,default"`
	Content   *messaging.Content `json:"content"`
	Template  *messaging.Content `json:"closed_window_content"`
	Purpose   *string            `json:"purpose"`
}

type ingestInput struct {
	ChannelID string                   `json:"channel_id"`
	Messages  []messaging.Inbound      `json:"messages,default"`
	Statuses  []messaging.StatusUpdate `json:"statuses,default"`
}

type ingested struct {
	accepted
	Ignored bool `json:"ignored,omitempty"`
}

type sentMessageInfo struct {
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
	Status         string `json:"status"`
}

func (m *message) information() *sentMessageInfo {
	return &sentMessageInfo{m.conversationID, m.id, m.status}
}

func requireSending(ctx context.Context) error {
	if err := access.Require(ctx, canView); err != nil {
		return err
	}
	return access.Require(ctx, canReply)
}

func replyOnRecord(ctx context.Context, input recordReplyInput) (*sentMessageInfo, error) {
	if err := requireSending(ctx); err != nil {
		return nil, err
	}
	if handled, working := agents.CurrentSubject(ctx); working && (handled.Type != strings.TrimSpace(input.RecordType) || handled.ID != strings.TrimSpace(input.RecordID)) {
		return nil, fault.New(fault.Forbidden, codeOtherRecord, "an agent can only reply on the record it is handling")
	}
	subject, err := records.Accessible(ctx, input.RecordType, input.RecordID, records.Reading)
	if err != nil {
		return nil, err
	}
	id, err := latestLinked(ctx, subject)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, fault.New(fault.Validation, codeNoConversation, "the record has no linked conversation to reply on")
	}
	found, err := reachable(ctx, canReply, id)
	if err != nil {
		return nil, err
	}
	content := messaging.Content{Type: messaging.TextContent}
	if input.FileID != nil {
		content = messaging.Content{Type: messaging.MediaContent, Kind: "document", FileID: strings.TrimSpace(*input.FileID)}
		if strings.TrimSpace(textOr(input.FileName)) != "" {
			content.Filename = input.FileName
		}
	}
	written, err := found.reply(ctx, input.Body, content)
	if err != nil {
		return nil, err
	}
	return written.information(), nil
}

func (i *sendInput) reader() (recipient, error) {
	switch {
	case i.Phone != nil && i.UserID == nil && i.Record == nil:
		return recipient{phone: *i.Phone}, nil
	case i.UserID != nil && i.Phone == nil && i.Record == nil:
		return recipient{userID: *i.UserID}, nil
	case i.Record != nil && i.Phone == nil && i.UserID == nil:
		return recipient{record: &change.Ref{Type: i.Record.RecordType, ID: i.Record.RecordID}}, nil
	}
	return recipient{}, invalidReply("phone", "inform one of phone, user_id or record")
}

func sendTo(ctx context.Context, input sendInput) (*sentMessageInfo, error) {
	if err := requireSending(ctx); err != nil {
		return nil, err
	}
	reader, err := input.reader()
	if err != nil {
		return nil, err
	}
	wanted := &outreach{to: reader, body: input.Body, content: (&ReplyRequest{Content: input.Content}).content(), template: input.Template, purpose: transactional}
	if input.About != nil {
		about, err := records.Accessible(ctx, input.About.RecordType, input.About.RecordID, records.Reading)
		if err != nil {
			return nil, err
		}
		wanted.about = &about
	}
	if input.ChannelID != nil {
		id, valid := clock.ParseID(strings.TrimSpace(*input.ChannelID))
		if !valid {
			return nil, noChannel()
		}
		wanted.channelID = id
	}
	if input.Purpose != nil {
		chosen, known := parsePurpose(*input.Purpose)
		if !known {
			return nil, invalidReply("purpose", "must be transactional or marketing")
		}
		wanted.purpose = chosen
	}
	written, err := wanted.send(ctx)
	if err != nil {
		return nil, err
	}
	return written.information(), nil
}

func ingestFromPlugin(ctx context.Context, input ingestInput) (*ingested, error) {
	missing := fault.New(fault.NotFound, codeChannelNotFound, "channel not found")
	execution := change.From(ctx).Execution
	id, valid := clock.ParseID(strings.TrimSpace(input.ChannelID))
	if execution == nil || execution.ExecutorKind != change.PluginExecutor || !valid {
		return nil, missing
	}
	found, err := findChannel(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil || found.enabled == nil || cmp.Or(found.enabled.Source, "-") != execution.Executor {
		return nil, missing
	}
	if len(input.Messages)+len(input.Statuses) > mostItems {
		return nil, fault.Newf(fault.Validation, codeTooManyItems, "send at most %d messages and statuses per call", mostItems)
	}
	if !found.active {
		return &ingested{Ignored: true}, nil
	}
	result, err := found.accept(ctx, &messaging.WebhookBatch{Messages: input.Messages, Statuses: input.Statuses})
	return &ingested{accepted: result}, err
}

var recordReplySchema = map[string]any{
	"type": "object", "required": []string{"record_type", "record_id", "body"}, "additionalProperties": false,
	"properties": map[string]any{
		"record_type": map[string]any{"type": "string", "description": "Type of the record whose conversation gets the reply, e.g. tickets.ticket"},
		"record_id":   map[string]any{"type": "string", "format": "uuid"},
		"body":        map[string]any{"type": "string", "minLength": 1, "maxLength": 4000, "description": "The message to the customer, in their language, ready to send"},
		"file_id":     map[string]any{"type": "string", "format": "uuid", "description": "A stored file to attach, e.g. the file_id of a document found in the document library"},
		"file_name":   map[string]any{"type": "string", "maxLength": 200, "description": "Name the customer sees for the attachment"},
	},
}

var operations = []any{
	module.Handle(module.Operation[ingestInput, *ingested]{Key: "messaging.ingest"}, module.Spec{
		Effect: module.Writes,
		Description: "Deliver messages received and delivery statuses of a channel provided by the calling plugin (only the plugin that contributes the channel kind may call it): " +
			"{ channel_id, messages: [{ external_id, from, from_name?, subject?, body, message_type, sent_at?, attachments?: [{ kind, mime_type?, filename?, file_id?, media_ref? }], option_id? }], " +
			"statuses: [{ external_id, status: sent|delivered|read|failed, at?, error? }] } -> { queued, statuses }",
	}, ingestFromPlugin),
	module.Handle(module.Operation[replyInput, *MessageItem]{Key: "messaging.reply"}, module.Spec{
		Effect: module.Writes, Durable: true,
		Description: "Queue a reply in a shared inbox conversation (needs messaging view and reply permissions): { conversation_id, body }",
	}, func(ctx context.Context, input replyInput) (*MessageItem, error) {
		return reply(ctx, input.ConversationID, input.ReplyRequest)
	}),
	module.Handle(module.Operation[recordReplyInput, *sentMessageInfo]{Key: "messaging.reply_on_record"}, module.Spec{
		Effect: module.External, Durable: true, AI: true, Input: recordReplySchema, Output: map[string]any{"type": "object"},
		Labels: field.Localized("Reply to the customer on the record's conversation", "Responder o cliente na conversa do registro"),
		Description: "Reply to the customer in the latest shared inbox conversation linked to a record, through the same channel (e-mail or WhatsApp), optionally with a stored file attached: " +
			"{ record_type, record_id, body, file_id?, file_name? } -> { conversation_id, message_id, status }",
	}, replyOnRecord),
	module.Handle(module.Operation[sendInput, *sentMessageInfo]{Key: "messaging.send_to"}, module.Spec{
		Effect: module.Writes, Durable: true,
		Description: "Queue a message to a phone, a user or a record with a phone, opening the conversation when there is none (needs messaging view and reply permissions; opt-outs and the reply window " +
			"of the channel apply): { channel_id?, phone? | user_id? | record?: { record_type, record_id }, about?: { record_type, record_id }, body?, content?, closed_window_content?, " +
			"purpose?: transactional|marketing } -> { conversation_id, message_id, status }",
	}, sendTo),
}

package messaging

import "aphel/fault"

const (
	codeChannelNotFound     = "messaging_channel_not_found"
	codeChannelInvalid      = "messaging_channel_invalid"
	codeChannelInUse        = "messaging_channel_in_use"
	codeChannelInactive     = "messaging_channel_inactive"
	codeChannelLimit        = "messaging_channel_limit_reached"
	codeConversationMissing = "messaging_conversation_not_found"
	codeAttachmentMissing   = "messaging_attachment_not_found"
	codeInvalidQuery        = "messaging_invalid_query"
	codeInvalidReply        = "messaging_invalid_reply"
	codeInvalidAssignee     = "messaging_invalid_assignee"
	codeInvalidTransfer     = "messaging_transfer_invalid"
	codeUndoUnavailable     = "messaging_transfer_undo_unavailable"
	codeRecordInaccessible  = "messaging_record_not_accessible"
	codeNoPhoneChannel      = "messaging_no_phone_channel"
	codeWithoutPhone        = "messaging_recipient_without_phone"
	codeNobodyActs          = "messaging_acting_user_unavailable"
	codeNoConversation      = "messaging_no_conversation"
	codeOtherRecord         = "messaging_reply_other_record"
	codeTooManyItems        = "messaging_ingest_too_large"
	codeNoNoticeChannel     = "messaging_no_notice_channel"
	codeWebhookUnknown      = "messaging_webhook_unknown"
	codeWebhookRejected     = "messaging_webhook_rejected"
	codeWebhookFailed       = "messaging_webhook_failed"
)

func noChannel() error {
	return fault.New(fault.NotFound, codeChannelNotFound, "messaging channel not found")
}

func noConversation() error {
	return fault.New(fault.NotFound, codeConversationMissing, "conversation not found")
}

func noAttachment() error {
	return fault.New(fault.NotFound, codeAttachmentMissing, "attachment not found")
}

func refused(code, message string, problems ...fault.Violation) error {
	failure := fault.New(fault.Validation, code, message)
	failure.Fields = problems
	return failure
}

func invalidReply(field, problem string) error {
	return refused(codeInvalidReply, "invalid message", fault.Violation{Field: field, Message: problem})
}

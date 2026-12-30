package automation

import (
	"aphel/access"
	"aphel/record"
)

const (
	Manage access.Permission = "automations.manage"

	Subject          = "automations.subject"
	AttachedToParent = "records.attached_to_parent"

	EventMessage = "automation.message"
	EventWebhook = "automation.webhook"

	RecordCreated   = "record.created"
	RecordUpdated   = "record.updated"
	RecordDeleted   = "record.deleted"
	Manual          = "manual"
	IncomingWebhook = "incoming_webhook"

	CreateTask          = "create_task"
	UpdateFields        = "update_fields"
	AssignOwner         = "assign_owner"
	AddTag              = "add_tag"
	RemoveTag           = "remove_tag"
	MoveStage           = "move_stage"
	CreateNote          = "create_note"
	SendNotification    = "send_notification"
	SendEmail           = "send_email"
	CallWebhook         = "call_webhook"
	CreateRelatedRecord = "create_related_record"

	MostRecipients = 20
	MostFields     = 30
	LongestTitle   = 255
	LongestBody    = 10_000
)

func Automatable(entity *record.Entity) bool {
	return entity != nil && (entity.Custom != nil || entity.Has(Subject))
}

func Attached(entity *record.Entity) bool { return entity != nil && entity.Has(AttachedToParent) }

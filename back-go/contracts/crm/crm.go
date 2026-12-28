package crm

import (
	"aphel/field"
	"aphel/record"
)

const (
	Contact       = "people.person"
	Company       = "organizations.organization"
	Deal          = "deals.deal"
	Product       = "catalog_items.item"
	Activity      = "tasks.task"
	ActivityType  = "tasks.type"
	Note          = "notes.note"
	Quote         = "quotes.quote"
	Proposal      = "proposals.proposal"
	Lead          = "leads.lead"
	Pipeline      = "workflow.pipeline"
	PipelineStage = "workflow.stage"
	LostReason    = "workflow.lost_reason"
)

const Sequenceable = "messaging.sequenceable"

func ActivitiesRelation() record.Relation {
	return record.Relation{Key: "tasks", Labels: field.Localized("Activities", "Atividades"), Target: Activity, Paths: []record.Path{
		{Kind: record.PolymorphicMany, TypeColumn: "record_type", IDColumn: "record_id"},
		{Kind: record.Linked, Table: "task_links", TypeColumn: "record_type", IDColumn: "record_id", TargetID: "activity_id"},
	}}
}

func EmailEngagementFields() []record.Field {
	return []record.Field{
		{Key: "last_contacted_at", Labels: field.Localized("Last contact", "Último contato"), Type: field.DateTime},
		{Key: "last_email_received_at", Labels: field.Localized("Last email received", "Último e-mail recebido"), Type: field.DateTime},
		{Key: "last_email_sent_at", Labels: field.Localized("Last email sent", "Último e-mail enviado"), Type: field.DateTime},
		{Key: "interaction_count", Labels: field.Localized("Email interactions", "Interações por e-mail"), Type: field.Number},
		{Key: "last_contacted_by", Labels: field.Localized("Last contacted by", "Último contato por"), Type: field.User},
	}
}

func EmailEngagementKeys() []string {
	var keys []string
	for _, known := range EmailEngagementFields() {
		keys = append(keys, known.Key)
	}
	return keys
}

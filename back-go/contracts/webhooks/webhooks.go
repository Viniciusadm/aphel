package webhooks

import (
	"aphel/module"
	"aphel/payload"
)

const Incoming = "webhooks.incoming"

var Contract = module.Contract{Name: "webhooks", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Incoming, Kind: module.ReferenceKey, Description: "An incoming webhook definition"},
}}

type ActionKind string

const (
	CreateRecord ActionKind = "create_record"
	UpsertRecord ActionKind = "upsert_record"
)

func (ActionKind) Choices() []string { return []string{string(CreateRecord), string(UpsertRecord)} }

type WebhookAction struct {
	payload.Strict
	Type             ActionKind     `json:"type"`
	RecordType       string         `json:"record_type"`
	MatchField       *string        `json:"match_field"`
	Fields           map[string]any `json:"fields,default"`
	AssignmentRuleID *string        `json:"assignment_rule_id"`
}

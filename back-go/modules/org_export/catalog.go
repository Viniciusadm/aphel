package org_export

import (
	"slices"
	"strings"

	"aphel/contracts/tagging"
	"aphel/contracts/tasks"
	"aphel/contracts/workflow"
	"aphel/record"
)

const (
	blobEntry    = "blob"
	recordsEntry = "records"
	datasetEntry = "dataset"

	eventsTable    = "domain_events"
	sharesTable    = "record_shares"
	webhooksTable  = "webhook_endpoints"
	filesTable     = "files"
	templatesTable = "email_templates"

	webhookWarning = "webhook_endpoints: signing secrets are not part of the backup; restored endpoints stay disabled until a new secret is generated"
)

type dataset struct {
	table   string
	folder  string
	early   bool
	updates bool
	warning string
	only    *record.Partition
}

var datasets = slices.Concat(
	listed("data", true, "teams", "team_memberships", "workflow_teams", "goals", "segments", "reports", "booking_availability", "meeting_types"),
	[]dataset{{table: webhooksTable, folder: "data", early: true, warning: webhookWarning}},
	listed("data", true, "task_recurrences"),
	listed("relations", false, "people_organizations", "deal_contacts", "record_relations", "taggings", "task_links", "attachments", sharesTable,
		"record_followers", "favorites", "deal_members", "deal_renewals"),
	listed("data", false, "line_items", "quote_items"),
	[]dataset{{table: templatesTable, folder: "data", only: &record.Partition{Column: "scope", Value: "personal"}}},
	[]dataset{{table: "quote_counters", folder: "data", updates: true}},
	listed("data", false, "activity_calls", "meeting_bookings", "reminders"),
	listed("history", false, "lead_disqualifications", "notes", eventsTable, "deal_stage_history", "lifecycle_stage_history"),
)

func listed(folder string, early bool, tables ...string) []dataset {
	found := make([]dataset, len(tables))
	for index, table := range tables {
		found[index] = dataset{table: table, folder: folder, early: early}
	}
	return found
}

func (d *dataset) path() string { return d.folder + "/" + d.table + ".jsonl" }

func (d *dataset) leavesOut(line row) bool {
	return d.table == "favorites" && line["favorite_type"] == "view"
}

type configKind string

const (
	pipeline     configKind = "pipeline"
	stage        configKind = "pipeline_stage"
	lostReason   configKind = "lost_reason"
	tag          configKind = "tag"
	activityType configKind = "activity_type"
	relationship configKind = "relationship"
)

type configSource struct {
	kind      configKind
	table     string
	reference string
}

var configSources = []configSource{
	{pipeline, "workflow", workflow.Pipelines},
	{stage, "workflow_stages", workflow.Stages},
	{lostReason, "lost_reasons", workflow.LostReason},
	{tag, "tags", tagging.TagReference},
	{activityType, "task_types", tasks.ActivityType},
}

func (c *configSource) path() string { return "config/items/" + string(c.kind) + ".jsonl" }

type role int

const (
	plain role = iota
	person
	configured
	cleared
)

var (
	people = []string{
		"owner_id", "user_id", "author_id", "created_by", "updated_by", "uploaded_by", "invited_by", "merged_by", "requested_by",
		"assigned_to", "added_by", "sent_by", "done_by", "shared_by", "host_user_id",
	}
	configuredColumns = map[string]configKind{
		"pipeline_id": pipeline, "stage_id": stage, "from_stage_id": stage, "lost_reason_id": lostReason,
		"activity_type_id": activityType, "tag_id": tag, "relationship_id": relationship,
	}
	actors         = []string{"lifecycle_stage_history.actor_id", "lead_disqualifications.actor_id"}
	clearedColumns = []string{
		"meeting_types.distribution_rule_id", "deal_members.role_id", "activity_calls.session_id", "lead_disqualifications.reason_id",
	}
)

func roleOf(table, column string) (role, configKind) {
	if slices.Contains(people, column) || slices.Contains(actors, table+"."+column) {
		return person, ""
	}
	if kind, known := configuredColumns[column]; known {
		return configured, kind
	}
	if slices.Contains(clearedColumns, table+"."+column) {
		return cleared, ""
	}
	return plain, ""
}

func recordPath(kind string) string { return "records/" + kind + ".jsonl" }

func inRestoreOrder(entities []*record.Entity) []*record.Entity {
	return slices.SortedFunc(slices.Values(entities), func(left, right *record.Entity) int {
		if left.Restores() != right.Restores() {
			return left.Restores() - right.Restores()
		}
		return strings.Compare(left.Type, right.Type)
	})
}

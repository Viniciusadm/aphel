package sequences

import (
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/booking"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/contracts/email"
	"aphel/contracts/people"
	cleanup "aphel/contracts/reference_cleanup"
	"aphel/contracts/sequences"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
)

const key = "sequences"

var (
	members = []string{"admin", "manager", "member"}
	shared  = []string{"sequence_id", "sequence_key", "sequence_name", "exit_reason"}
	leaving = []string{
		email.EventReceived, email.EventOpened, email.EventBounced, booking.EventBooked, deals.Won, deals.Lost, contactDeleted, email.EventObjectionAdded,
	}
)

var Module = module.Module{
	Key:         key,
	Name:        "Sequences",
	Description: "Sales sequences (cadences): steps, enrollments, automatic exits, sending limits and per-step metrics",
	After:       []string{"email", "people", "tasks"},
	Permissions: []access.Definition{
		{Permission: crm.ReadSequences, RecordScoped: true, Roles: members},
		{Permission: crm.EnrollSequences, RecordScoped: true, Roles: members},
		{Permission: crm.ManageSequences, Roles: members[:1]},
	},
	Contracts: []module.Contract{sequences.Contract},
	Routes:    routes,
	Tables:    []string{"sequence_enrollments", "sequence_step_runs", "sequence_steps", "sequences"},
	Jobs:      map[string]jobs.Handler{tickJob: dispatch, stepJob: runStep},
	Schedules: []jobs.Schedule{{Kind: tickJob, Cron: "0 * * * * *", MaxAttempts: 1}},
	Consumers: []outbox.Consumer{
		{Name: "sequences.exits", Accepts: func(event string) bool { return slices.Contains(leaving, event) }, Consume: follow},
	},
	Public: []change.PublicEvent{
		{Type: enrolled, Resource: people.Resource, Description: "A contact was enrolled in a sequence", Context: shared},
		{Type: completed, Resource: people.Resource, Description: "A contact went through every step of a sequence", Context: shared},
		{Type: exited, Resource: people.Resource, Description: "A contact left a sequence (reply, meeting, deal won or lost, bounce, objection or removal)", Context: shared},
	},
	Hooks: []module.HookInfo{{
		Key: stepRunning.Key, Args: stepRunning.Args, Uses: []module.HookKind{module.Veto},
		Description: "Before a sequence step runs; a definitive error removes the contact from the sequence, a transient one retries the job",
	}},
	Extensions: slices.Concat([]any{
		sequences.Enrollment(enroller{}), configuration.Section(section{}), enrollAction,
		&configuration.References{Kind: sequenceKind, PackageKeys: packageKeys, Keys: sequenceKeys},
		&cleanup.Reference{Kinds: []string{templateReference, mailboxReference}, Removed: referenceRemoved},
		&record.Hooks{Types: []string{crm.Contact}, Purged: contactPurged},
	}, stepForPlugins, operations),
	Migrations: []module.Migration{{Version: 1, Description: "create sequences", File: "0001_create_sequences.sql"}},
}

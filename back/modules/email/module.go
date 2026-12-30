package email

import (
	"slices"

	"aphel/access"
	"aphel/contracts/configuration"
	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/contracts/messaging"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
)

const (
	outgoingDescription = "Before an e-mail is saved and sent; record_type is the linked record's type (or email when unlinked); values: { mailbox_id, sender_id, from, to, cc, bcc, " +
		"subject, body: { text, html }, record, thread_id, scheduled, tracking }. Return { subject?, body?: { text?, html? } } to change them (html is sanitized)"
	ownerEmailDescription = "Sends an e-mail to the record (its e-mail field or fixed addresses) from the mailbox of the record owner, with a template or a subject and body, " +
		"and optionally up to 5 attached files by id (a template such as {{trigger.payload.signed_file_id}} attaches the file of the event)"
	sendDescription = "Send (or schedule) an e-mail from one of the acting user's mailboxes through the delivery queue: { to: [{ address, name? }], cc?, bcc?, mailbox_id?, " +
		"subject?, body_html?, body_text?, template_id?, record?: { record_type, record_id }, reply_to_message_id?, attachment_file_ids?, scheduled_at?, tracking? }"
)

var everyone = []string{"admin", "manager", "member"}

var Module = module.Module{
	Key:         moduleKey,
	Name:        "Email",
	Description: "Personal mailboxes, synchronization, conversations linked to records, sending, templates and tracking",
	Routes:      routes,
	Tables:      []string{"mailboxes", "mailbox_sync_failures"},
	Permissions: []access.Definition{
		{Permission: canRead, RecordScoped: true, Roles: everyone},
		{Permission: canSend, RecordScoped: true, Roles: everyone},
	},
	Jobs:      map[string]jobs.Handler{dispatchJob: dispatchSync, mailboxJob: runSync, sendJob: runSend},
	Schedules: []jobs.Schedule{{Kind: dispatchJob, Cron: "0 * * * * *", MaxAttempts: 1}},
	Consumers: []outbox.Consumer{
		{Name: "email.reply_detection", Accepts: func(event string) bool { return event == contract.EventReceived }, Consume: detectReply},
		{Name: "email.engagement", Accepts: func(event string) bool {
			return slices.Contains([]string{contract.EventReceived, eventSent, eventLinked, eventUnlinked}, event)
		}, Consume: countEngagement},
	},
	Contracts: []module.Contract{contract.Contract, messaging.Contract},
	Hooks: []module.HookInfo{
		{Key: OutgoingEmail.Key, Args: OutgoingEmail.Args, Uses: []module.HookKind{module.Filter}, Description: "An e-mail before it is saved and sent; without recipients or subject the send fails with 422"},
		{Key: InboundLinking.Key, Args: InboundLinking.Args, Uses: []module.HookKind{module.Filter}, Description: "The records an incoming e-mail is linked to automatically by the mailbox synchronization"},
	},
	Extensions: slices.Concat([]any{
		contract.Sender(sender{}), contract.AutomationReader(reader{}), mailboxes.Grants(grants{}), imapProvider, newChannel(), followedMail, timelineMail,
		configuration.Section(section{}), sendOwnerEmail,
		files.Reference{Table: "email_messages", Column: "body_file_id"},
		files.Reference{Table: "email_attachments", Column: "file_id"},
	}, triggers, operations, forwardedOutgoing()),
	Migrations: []module.Migration{
		{Version: 1, Description: "create mailboxes and conversations", File: "0001_create_mailboxes.sql"},
		{Version: 2, Description: "create email settings", File: "0002_create_email_settings.sql"},
		{Version: 3, Description: "create email templates and tracking", File: "0003_create_email_templates.sql"},
	},
}

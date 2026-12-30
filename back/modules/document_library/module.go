package document_library

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/configuration"
	"aphel/field"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
	"aphel/sitepack"
)

const (
	key = "document_library"

	canRead   access.Permission = "document_library.read"
	canUpload access.Permission = "document_library.upload"
	canManage access.Permission = "document_library.manage"

	eventExpired  = "document.expired"
	eventExpiring = "document.expiring"
	eventMissing  = "document.missing"
)

var Module = module.Module{
	Key:         key,
	Name:        "Document library",
	Description: "Documents kept for each record by type (certificates, contracts, monthly tax slips): recognized from the text or the file name, matched to their owner, versioned, with validity and expiry, and a queue for what needs a person",
	Permissions: []access.Definition{
		{Permission: canRead, RecordScoped: true, Roles: []string{"admin", "manager", "member"}},
		{Permission: canUpload, RecordScoped: true, Roles: []string{"admin", "manager", "member"}},
		{Permission: canManage, Roles: []string{"admin", "manager"}},
	},
	Tables:   []string{kindsTable, documentsTable, inboxTable, rulesTable, gapsTable, downloadsTable},
	Entities: entities,
	Migrations: []module.Migration{
		{Version: 1, Description: "create document library", File: "0001_create_document_library.sql"},
		{Version: 2, Description: "document type tracking field", File: "0002_document_type_tracking_field.sql"},
	},
	Routes:    routes,
	Jobs:      map[string]jobs.Handler{expireJob: watch},
	Schedules: []jobs.Schedule{{Kind: expireJob, Cron: "0 15 3 * * *", MaxAttempts: 3}},
	Extensions: []any{
		&record.Hooks{Types: []string{documentKind}, Saving: onlyByUpload},
		files.Reference{Table: documentsTable, Column: "file_id"},
		files.Reference{Table: inboxTable, Column: "file_id"},
		configuration.Section(section),
		portalSection,
		sitepack.CoreIslands(key, portalIsland),
		intake,
		module.Handle(deliverOperation, module.Spec{
			Description: "Deliver a document of a known type to a record, as a plugin that fetched it (a certificate, a tax slip): { record_type, record_id, document_type (key), file_name, content_base64 (up to 20 MB), issued_on?, expires_on?, identifier?, source_detail?, replaces? } -> { outcome: stored|already_stored|pending, document_id?, pending_id?, reason? }. Dates the caller gives win over what is read from the text. With replaces true (a fresh copy fetched from the issuing agency) the document replaces the one of the same date or a newer one instead of waiting in the pending documents. Needs document_library.upload and read access to the record",
			Effect:      module.Writes,
		}, deliver),
		module.Handle(findOperation, module.Spec{
			Description: "Latest document of each type kept for a record, or of one type, or the one of a given month (period YYYY-MM, the competência), with its file, whether it is still valid today and the months kept for that type: { record_type, record_id, document_type? (key), period? } -> { today, items: [{ document_id, document_type, document_type_name, file_id, file_name, issued_on, expires_on, period, valid, periods_kept }] }",
			Labels:      field.Localized("Find documents", "Buscar documentos do registro"), Permission: canRead, Effect: module.Reads, AI: true,
			Input: findSchema, Output: map[string]any{"type": "object"},
		}, find),
		concerning(eventExpiring, "Documento perto de vencer", "Quando um documento entra na antecedência de aviso do seu tipo"),
		concerning(eventExpired, "Documento vencido", "Quando a validade de um documento passa"),
		concerning(eventMissing, "Documento esperado faltando", "Quando um registro não tem um documento de um tipo esperado"),
	},
}

func ownerIn(payload any) (owner change.Ref, found bool) {
	values, _ := payload.(map[string]any)
	owner.Type, _ = values["record_type"].(string)
	written, _ := values["record_id"].(string)
	owner.ID, found = clock.ParseID(written)
	return owner, found && owner.Type != ""
}

func concerning(event, label, description string) *automation.Trigger {
	trigger := automation.OnEvent(event, label, description)
	trigger.Candidates = func(_ context.Context, happened *change.Event) ([]automation.Candidate, error) {
		var subjects []change.Ref
		if happened.Record != nil {
			subjects = append(subjects, *happened.Record)
		}
		if owner, found := ownerIn(happened.Payload); found && !slices.Contains(subjects, owner) {
			subjects = append(subjects, owner)
		}
		candidates := make([]automation.Candidate, len(subjects))
		for index, subject := range subjects {
			candidates[index] = automation.Candidate{Record: subject, Moment: automation.MomentOf(event, happened)}
		}
		return candidates, nil
	}
	return trigger
}

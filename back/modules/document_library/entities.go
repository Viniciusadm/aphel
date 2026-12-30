package document_library

import (
	"context"

	"aphel/contracts/automation"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/record"
)

const (
	documentKind = "document_library.document"
	typeKind     = "document_library.type"
)

func declared(key, english, portuguese string, kind field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: kind}
}

func settled(fixed record.Field, options ...field.Choice) record.Field {
	fixed.ReadOnly, fixed.Options = true, options
	return fixed
}

func kindFields() []record.Field {
	name := declared("name", "Name", "Nome", field.Text)
	name.Searchable = true
	return append([]record.Field{
		name,
		declared("key", "Key", "Chave", field.Text),
		declared("group_name", "Group", "Grupo", field.Text),
		declared("is_active", "Active", "Ativo", field.Checkbox),
		settled(declared("tracking_field", "Tracked by field", "Acompanhar pelo campo", field.Text)),
	}, record.Timestamps()...)
}

func documentFields() []record.Field {
	name := declared("name", "Name", "Nome", field.Text)
	name.Required, name.Searchable = true, true
	kind := settled(record.Lookup("document_type_id", field.Localized("Type", "Tipo"), typeKind))
	kind.Required = true
	return append([]record.Field{
		name, kind,
		settled(declared("record_type", "Kind of record", "Tipo de registro", field.Text)),
		settled(declared("record_id", "Record", "Registro", field.Text)),
		declared("period", "Month", "Competência", field.Date),
		declared("identifier", "Number", "Número", field.Text),
		declared("issued_on", "Issued on", "Emitido em", field.Date),
		declared("expires_on", "Valid until", "Válido até", field.Date),
		settled(declared("status", "Status", "Situação", field.Select),
			field.Choice{Value: statusValid, Labels: field.Localized("Valid", "Válido"), Color: "#1a7f37"},
			field.Choice{Value: statusExpired, Labels: field.Localized("Expired", "Vencido"), Color: "#cf222e"},
			field.Choice{Value: statusReplaced, Labels: field.Localized("Replaced", "Substituído"), Color: "#6e7781"}),
		settled(declared("source", "Source", "Origem", field.Select),
			field.Choice{Value: fromUpload, Labels: field.Localized("Upload", "Envio pela tela")},
			field.Choice{Value: fromConnector, Labels: field.Localized("Local connector", "Conector local")},
			field.Choice{Value: fromPlugin, Labels: field.Localized("Plugin", "Plugin")}),
		declared("notes", "Notes", "Observações", field.LongText),
		settled(declared("created_by", "Added by", "Adicionado por", field.User)),
	}, record.Timestamps()...)
}

var entities = []*record.Entity{
	{
		Type: typeKind, Table: kindsTable, Storage: record.Native, Title: "name", Read: canRead, Fields: kindFields(),
		Traits: record.Traits{
			record.Global: nil, record.PluralLabels: field.Localized("Document types", "Tipos de documento"),
			record.SingularLabels: field.Localized("Document type", "Tipo de documento"),
		},
	},
	{
		Type: documentKind, Event: "document", Table: documentsTable, Storage: record.Native, Title: "name", Generic: true,
		Read: canRead, Create: canManage, Update: canUpload, Delete: canManage, Fields: documentFields(),
		Traits: record.Flags(record.PrimaryType, automation.Subject).With(record.Traits{
			record.PluralLabels: field.Localized("Documents", "Documentos"), record.SingularLabels: field.Localized("Document", "Documento"),
		}),
		FreeText: []string{"notes"},
	},
}

func onlyByUpload(_ context.Context, _ *database.Tx, draft *record.Draft) error {
	if draft.Mode == record.Creating {
		return fault.New(fault.Validation, codeDocumentInvalid, "documents are added by uploading a file to the document library")
	}
	return nil
}

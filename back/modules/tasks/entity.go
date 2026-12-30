package tasks

import (
	"aphel/access"
	"aphel/contracts/assignment"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/exports"
	"aphel/contracts/privacy"
	"aphel/contracts/tasks"
	"aphel/fault"
	"aphel/field"
	"aphel/record"
	"aphel/records"
)

const (
	kind     = tasks.Record
	typeKind = crm.ActivityType
	links    = "task_links"

	invalid     = "invalid activity"
	typeMissing = "activity type was not found"
	notMember   = "user is not a member of the organization"
)

func localized(key string, english, portuguese string, shape field.Type) record.Field {
	return record.Field{Key: key, Labels: field.Localized(english, portuguese), Type: shape}
}

func attachedTo(key, label, target string) record.Relation {
	return record.Relation{Key: key, Labels: field.Labels{"en": label}, Target: target, Paths: []record.Path{
		{Kind: record.Polymorphic, TypeColumn: "record_type", IDColumn: "record_id"},
		{Kind: record.Linked, Table: links, IDColumn: "activity_id", TargetType: "record_type", TargetID: "record_id"},
	}}
}

func taskFields() []record.Field {
	title := localized("title", "Title", "Título", field.Text)
	title.Required, title.Searchable = true, true
	status := localized("status", "Status", "Situação", field.Select)
	status.Options = []field.Choice{
		{Value: string(open), Labels: field.Localized("Open", "Aberta"), Color: "#1f6feb"},
		{Value: string(done), Labels: field.Localized("Done", "Concluída"), Color: "#1a7f37"},
		{Value: string(canceled), Labels: field.Localized("Canceled", "Cancelada"), Color: "#6e7781"},
	}
	priority := localized("priority", "Priority", "Prioridade", field.Select)
	priority.Options = []field.Choice{
		{Value: string(low), Labels: field.Localized("Low", "Baixa"), Color: "#6e7781"},
		{Value: string(normal), Labels: field.Localized("Normal", "Normal"), Color: "#1f6feb"},
		{Value: string(high), Labels: field.Localized("High", "Alta"), Color: "#bf8700"},
		{Value: string(urgent), Labels: field.Localized("Urgent", "Urgente"), Color: "#cf222e"},
	}
	author := localized("created_by", "Created by", "Criada por", field.User)
	author.ReadOnly = true
	latitude, longitude := localized("location_latitude", "Latitude", "Latitude", field.Number), localized("location_longitude", "Longitude", "Longitude", field.Number)
	latitude.Personal, longitude.Personal = true, true
	return append([]record.Field{
		title,
		record.Lookup("activity_type_id", field.Localized("Type", "Tipo"), typeKind),
		status, priority,
		localized("due_at", "Due date", "Prazo", field.DateTime),
		localized("completed_at", "Completed at", "Concluída em", field.DateTime),
		localized("owner_id", "Owner", "Responsável", field.User),
		author,
		localized("record_type", "Record type", "Tipo do registro", field.Text),
		localized("record_id", "Record", "Registro", field.Text),
		localized("duration_minutes", "Duration (min)", "Duração (min)", field.Number),
		localized("description", "Description", "Descrição", field.LongText),
		latitude, longitude,
		localized("location_accuracy_m", "Location accuracy (m)", "Precisão da localização (m)", field.Number),
		localized("location_captured_at", "Location captured at", "Localização capturada em", field.DateTime),
	}, record.Timestamps()...)
}

var entity = &record.Entity{
	Type: kind, Event: "activity", Table: "tasks", Storage: record.Native,
	OwnerColumn: "owner_id", DeletedColumn: "deleted_at", Title: "title",
	Read: crm.ReadTasks, Create: crm.CreateTasks, Update: crm.UpdateTasks, Delete: crm.DeleteTasks,
	Fields: taskFields(),
	Relations: []record.Relation{
		attachedTo("contact", "Contato", crm.Contact), attachedTo("company", "Empresa", crm.Company), attachedTo("deal", "Oportunidade", crm.Deal),
	},
	Traits: record.Flags(
		exports.Exportable, "privacy.personal_data", "notifications.subject", automation.Subject, automation.AttachedToParent, "validation_rules.subject", record.PrimaryType,
	).With(privacy.Protects("priority", "status", "activity_type_id")).With(record.Traits{
		assignment.Workload:   assignment.WorkloadMapping{StateField: "status", ActiveStates: []string{string(open)}},
		record.WebPath:        "tasks",
		record.PluralLabels:   field.Localized("Activities", "Atividades"),
		record.SingularLabels: field.Localized("Activity", "Atividade"),
	}),
	FreeText:     []string{"description"},
	Locked:       []string{"title", "status", "activity_type_id", "record_type", "record_id"},
	RestoreOrder: 5,
}

var typeEntity = &record.Entity{
	Type: typeKind, Table: "task_types", Storage: record.Native, Title: "name", Read: crm.ReadTasks,
	Fields: append([]record.Field{
		{Key: "name", Labels: field.Labels{"en": "Name"}, Type: field.Text},
		{Key: "is_active", Labels: field.Labels{"en": "Active"}, Type: field.Checkbox},
	}, record.Timestamps()...),
	Traits: record.Flags(record.Global, record.PrimaryType).With(record.Traits{
		record.PluralLabels:   field.Localized("Activity types", "Tipos de atividade"),
		record.SingularLabels: field.Localized("Activity type", "Tipo de atividade"),
	}),
}

func missing() error {
	return fault.New(fault.NotFound, "activity_not_found", "activity was not found")
}

func denied(permission access.Permission) error {
	action := "update"
	if permission == crm.DeleteTasks {
		action = "delete"
	}
	return fault.New(fault.Forbidden, access.CodePermissionDenied, "missing permission to "+action+" this activity")
}

var writing = &records.Kind{
	Invalid: invalid,
	Stamped: true,
	Missing: missing,
	Denied:  denied,
	Wording: map[string]string{
		"title: " + field.Required:                        "must not be empty",
		"due_at: must be an RFC 3339 date and time":       mustBeInstant,
		"completed_at: must be an RFC 3339 date and time": mustBeInstant,
		"owner_id: " + field.InvalidReference:             notMember,
		"owner_id: must be a user id":                     notMember,
		"owner_id: " + field.ReferenceNotFound:            notMember,
		"activity_type_id: must be a record id":           typeMissing,
		"activity_type_id: " + field.ReferenceNotFound:    typeMissing,
	},
	Body:    readBody,
	Prepare: prepare,
	Columns: columns,
	Storing: storing,
	Removed: removed,
	Payload: payloadOf,
	Show:    show,
}

func init() { entity.Handler = writing }

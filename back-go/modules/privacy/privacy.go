package privacy

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/privacy"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/module"
	"aphel/record"
	"aphel/redaction"
	"aphel/tenant"
)

const (
	requestType = "privacy.privacy_request"
	policyType  = "privacy.retention_policy"
	runType     = "privacy.retention_run"

	codeRequestNotFound = "privacy_request_not_found"
	codeNotPending      = "privacy_request_not_pending"
	codeUnavailable     = "privacy_export_unavailable"
	codeInvalidTerm     = "invalid_subject_term"
	codeNoTargets       = "privacy_targets_empty"
	codePolicyNotFound  = "retention_policy_not_found"
	codePreviewRequired = "retention_preview_required"
	codePolicyLimit     = "retention_policy_limit"

	subjectSearched = "privacy.subject_searched"

	mostFound     = 100
	longestReason = 500
)

var systemActor = change.Actor{Kind: "system"}

type user struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
}

func userOf(id, name *string) *user {
	if id == nil {
		return nil
	}
	found := &user{ID: *id}
	if name != nil {
		found.Name = *name
	}
	return found
}

func bySystem(ctx context.Context) context.Context {
	return change.By(access.With(ctx, access.System()), systemActor)
}

func transaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func personal(entity *record.Entity) bool {
	return entity != nil && entity.Has(contract.PersonalData)
}

func retainable(entity *record.Entity) bool {
	return entity != nil && entity.DeletedColumn != "" && entity.ArchivedColumn != ""
}

func columnOf(known *fields.Resolved) string {
	switch {
	case known.Custom():
		return ""
	case known.ColumnName != nil:
		return *known.ColumnName
	case known.System != nil:
		return known.System.StoredIn()
	}
	return ""
}

func required(known *fields.Resolved) bool {
	return known.Required || known.System != nil && known.System.Required
}

func sensitive(known *fields.Resolved) bool {
	return known.Sensitive || known.System != nil && known.System.Sensitive
}

func personalFields(ctx context.Context, entity *record.Entity) ([]*fields.Resolved, error) {
	set, err := fields.All(ctx, entity)
	if err != nil {
		return nil, err
	}
	var found []*fields.Resolved
	for index := range set.Fields {
		if known := &set.Fields[index]; known.Personal && (known.Custom() || columnOf(known) != "") {
			found = append(found, known)
		}
	}
	return found, nil
}

type shownEntity struct {
	RecordType string            `json:"record_type"`
	Labels     map[string]string `json:"labels"`
	Personal   bool              `json:"personal_data"`
	Retention  bool              `json:"retention"`
}

type shownSource struct {
	Key    string            `json:"key"`
	Labels map[string]string `json:"labels"`
}

type catalog struct {
	Entities []shownEntity `json:"entities"`
	Sources  []shownSource `json:"sources"`
}

func handled(ctx context.Context, wanted func(*record.Entity) bool) ([]*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var declared []*record.Entity
	var tables []string
	for _, entity := range registry.All() {
		if wanted(entity) {
			declared, tables = append(declared, entity), append(tables, entity.Table)
		}
	}
	existing, err := existingTables(ctx, tables)
	return slices.DeleteFunc(declared, func(entity *record.Entity) bool { return !slices.Contains(existing, entity.Table) }), err
}

func describe(ctx context.Context) (*catalog, error) {
	if err := access.Require(ctx, access.PrivacyManage); err != nil {
		return nil, err
	}
	entities, err := handled(ctx, func(entity *record.Entity) bool { return personal(entity) || retainable(entity) })
	if err != nil {
		return nil, err
	}
	shown := &catalog{Entities: make([]shownEntity, len(entities))}
	for index, entity := range entities {
		shown.Entities[index] = shownEntity{RecordType: entity.Type, Labels: entity.PluralLabels(), Personal: personal(entity), Retention: retainable(entity)}
	}
	slices.SortFunc(shown.Entities, func(a, b shownEntity) int {
		if a.RecordType < b.RecordType {
			return -1
		}
		return 1
	})
	shown.Sources, err = shownSources(ctx)
	return shown, err
}

type shownRef struct {
	RecordType string `json:"record_type"`
	ID         string `json:"id"`
}

type shownAttachment struct {
	ID        string       `json:"id"`
	FileID    string       `json:"file_id"`
	FileName  string       `json:"file_name"`
	Type      string       `json:"mime_type"`
	Size      int64        `json:"size"`
	Record    shownRef     `json:"record"`
	CreatedAt clock.Moment `json:"created_at"`

	storageKey string
}

func (a *shownAttachment) file() *files.File {
	return &files.File{ID: a.FileID, StorageKey: a.storageKey, Name: a.FileName, Type: a.Type, Size: a.Size}
}

type shownRecord struct {
	RecordType string   `json:"record_type"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Subtitle   *string  `json:"subtitle"`
	Matched    []string `json:"matched_fields"`
	Archived   bool     `json:"archived"`
	Deleted    bool     `json:"deleted"`
}

type shownItem struct {
	Source   string    `json:"source"`
	ID       string    `json:"id"`
	Record   *shownRef `json:"record"`
	Title    string    `json:"title"`
	Excerpt  *string   `json:"excerpt"`
	Reason   string    `json:"reason"`
	Metadata any       `json:"metadata"`
}

type findings struct {
	Kind        redaction.SubjectKind `json:"kind"`
	Label       string                `json:"label"`
	Records     []shownRecord         `json:"records"`
	Items       []shownItem           `json:"items"`
	Sources     []shownSource         `json:"sources"`
	Attachments []shownAttachment     `json:"attachments"`
}

func invalidSource(message string) error { return fault.New(fault.Configuration, "", message) }

package privacy

import (
	"context"
	"time"

	"aphel/change"
	"aphel/database"
	"aphel/field"
	"aphel/module"
	"aphel/record"
	"aphel/redaction"
)

const PersonalData = "privacy.personal_data"

const (
	fieldsTrait    = "privacy.fields"
	retentionTrait = "privacy.retention"
)

var Contract = module.Contract{Name: "privacy", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "privacy.source", Kind: module.ExtensionPointKey, Description: "Owner-managed personal content discovery, export and erasure"},
	{Key: "privacy.data_subject", Kind: module.ExtensionPointKey, Description: "External data subject lifecycle handlers"},
}}

type Action string

const (
	Export    Action = "export"
	Anonymize Action = "anonymize"
	Delete    Action = "delete"
)

func (Action) Choices() []string {
	return []string{string(Export), string(Anonymize), string(Delete)}
}

type Target struct {
	Source string `json:"source"`
	ID     string `json:"id"`
}

type Item struct {
	Target   Target
	Record   *change.Ref
	Title    string
	Excerpt  *string
	Reason   string
	Metadata any
}

type Snapshot struct {
	Data        []any
	Identifiers []any
}

type Erased struct {
	Affected    int
	StorageKeys []string
}

type Request struct {
	ID        string
	Action    Action
	Records   []change.Ref
	Items     []string
	Redaction *redaction.Redaction
	At        time.Time
}

type Source struct {
	Key        string
	EntityType string
	Labels     field.Labels
	Available  func(ctx context.Context) (bool, error)
	Inactive   func(ctx context.Context, s *database.Statement, kind string, threshold time.Time) error
	Search     func(ctx context.Context, subject *redaction.Subject, records []change.Ref, limit int) ([]Item, error)
	Existing   func(ctx context.Context, ids []string) ([]string, error)
	Snapshot   func(ctx context.Context, records []change.Ref, ids []string) (*Snapshot, error)
	Erase      func(ctx context.Context, tx *database.Tx, request *Request) (Erased, error)
	Redact     func(ctx context.Context, tx *database.Tx, wanted *redaction.Redaction) (int, error)
}

type SubjectRequest struct {
	ID      string
	Action  Action
	Records []change.Ref
}

type SubjectOutcome struct {
	Source string
	Data   any
	Err    error
}

type SubjectSource func(ctx context.Context, request *SubjectRequest) []SubjectOutcome

type protection struct {
	Fields []string `json:"protected_fields"`
}

type recency struct {
	Fields []string `json:"recency_fields"`
}

func Protects(fields ...string) record.Traits { return record.Traits{fieldsTrait: protection{fields}} }

func RecentBy(fields ...string) record.Traits { return record.Traits{retentionTrait: recency{fields}} }

func ProtectedFields(entity *record.Entity) ([]string, error) {
	found, _, err := record.TraitOf[protection](entity, fieldsTrait)
	return found.Fields, err
}

func RecencyFields(entity *record.Entity) ([]string, error) {
	found, _, err := record.TraitOf[recency](entity, retentionTrait)
	return found.Fields, err
}

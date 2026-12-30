package imports

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

const (
	Key         = "imports"
	Importable  = "imports.importable"
	FieldPolicy = "imports.fields"
)

var Contract = module.Contract{Name: "imports", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: FieldPolicy, Kind: module.ExtensionPointKey, Description: "Owner-declared import fields, aliases and reference creation policy"},
}}

type Policy struct {
	_             payload.Strict
	Excluded      []string            `json:"excluded_fields,default"`
	Aliases       map[string][]string `json:"aliases,default"`
	SatisfiedBy   map[string]string   `json:"satisfied_by,default"`
	LabelCreation bool                `json:"label_creation,default"`
}

func PolicyOf(entity *record.Entity) (Policy, error) {
	policy, _, err := record.TraitOf[Policy](entity, FieldPolicy)
	return policy, err
}

type Encoding string

const (
	UTF8        Encoding = "utf-8"
	Windows1252 Encoding = "windows-1252"
)

type Row struct {
	Index int      `json:"row_index"`
	Cells []string `json:"cells"`
}

type Source struct {
	Encoding  Encoding
	Delimiter byte
	Headers   []string
	Rows      []Row
}

type Sources interface {
	Parse(content []byte) (*Source, error)
	RecordByLabel(ctx context.Context, recordType, label string) (id string, err error)
	MemberByEmail(ctx context.Context, email string) (id string, err error)
}

func SourcesOf(ctx context.Context) (Sources, error) {
	return module.Require[Sources](ctx, "import_sources_unavailable", "import sources are not enabled")
}

type DuplicateKey string

const (
	NoKey      DuplicateKey = "none"
	ByEmail    DuplicateKey = "email"
	ByPhone    DuplicateKey = "phone"
	ByDomain   DuplicateKey = "domain"
	ByName     DuplicateKey = "name"
	ByDocument DuplicateKey = "document"
)

func (DuplicateKey) Choices() []string {
	return []string{"none", "email", "phone", "domain", "name", "document"}
}

type DuplicateStrategy string

const (
	Skip   DuplicateStrategy = "skip"
	Update DuplicateStrategy = "update"
	Create DuplicateStrategy = "create"
)

func (DuplicateStrategy) Choices() []string { return []string{"skip", "update", "create"} }

type Options struct {
	DuplicateKey       DuplicateKey      `json:"duplicate_key"`
	DuplicateStrategy  DuplicateStrategy `json:"duplicate_strategy"`
	CreateMissing      bool              `json:"create_missing_references"`
	DistributionRuleID *string           `json:"distribution_rule_id"`
}

type Totals struct {
	Total    int64 `json:"total"`
	Pending  int64 `json:"pending"`
	Imported int64 `json:"imported"`
	Updated  int64 `json:"updated"`
	Skipped  int64 `json:"skipped"`
	Failed   int64 `json:"failed"`
}

type Target struct {
	CanCreate      bool    `json:"can_create_reference"`
	Key            string  `json:"key"`
	Label          string  `json:"label"`
	FieldType      string  `json:"field_type"`
	Required       bool    `json:"required"`
	Custom         bool    `json:"is_custom"`
	RelationTarget *string `json:"relation_target"`
	Multiple       bool    `json:"multiple"`
	SatisfiedBy    *string `json:"satisfied_by"`
}

type Job struct {
	ID            string         `json:"id"`
	RecordType    string         `json:"record_type"`
	Status        string         `json:"status"`
	FileID        *string        `json:"file_id"`
	RedactedAt    *clock.Moment  `json:"privacy_redacted_at"`
	FileName      string         `json:"file_name"`
	Encoding      Encoding       `json:"encoding"`
	Delimiter     string         `json:"delimiter"`
	Headers       []string       `json:"headers"`
	Preview       []Row          `json:"preview"`
	RowCount      int            `json:"row_count"`
	Mapping       []*string      `json:"mapping"`
	Options       Options        `json:"options"`
	Totals        Totals         `json:"totals"`
	ErrorFileID   *string        `json:"error_file_id"`
	RetryOf       *string        `json:"retry_of"`
	FailureReason *string        `json:"failure_reason"`
	CreatedBy     string         `json:"created_by"`
	CreatedAt     clock.Moment   `json:"created_at"`
	UpdatedAt     clock.Moment   `json:"updated_at"`
	StartedAt     *clock.Moment  `json:"started_at"`
	FinishedAt    *clock.Moment  `json:"finished_at"`
	Targets       []Target       `json:"targets"`
	DuplicateKeys []DuplicateKey `json:"duplicate_keys"`
}

type Draft struct {
	RecordType string
	FileName   string
	Content    []byte
	RetryOf    *string
	IP         *string
}

type Drafts interface {
	CreatePermission(ctx context.Context, recordType string) (access.Permission, bool)
	Create(ctx context.Context, draft Draft) (*Job, error)
	Configure(ctx context.Context, id string, mapping []*string, preferred DuplicateKey) (*Job, error)
}

func DraftsOf(ctx context.Context) (Drafts, error) {
	return module.Require[Drafts](ctx, "import_drafts_unavailable", "import drafts are not enabled")
}

var plainLetters = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n", "ý", "y", "ÿ", "y")

func NormalizeLabel(written string) string {
	return strings.Join(strings.FieldsFunc(plainLetters.Replace(strings.ToLower(written)), func(letter rune) bool {
		return (letter < 'a' || letter > 'z') && (letter < '0' || letter > '9')
	}), " ")
}

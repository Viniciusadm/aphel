package reading

import (
	"aphel/clock"
	"aphel/payload"
)

const (
	None         = "none"
	FixedDays    = "fixed_days"
	FromDocument = "from_document"

	Replace  = "replace"
	Sequence = "sequence"
	Period   = "period"

	usualWarning = 30
)

type Scope string

const (
	Header   Scope = "header"
	Line     Scope = "line"
	Anywhere Scope = "anywhere"
)

func (Scope) Choices() []string { return []string{"header", "line", "anywhere"} }

type Rule struct {
	Scope    Scope   `json:"scope"`
	Line     *uint32 `json:"line,omitempty"`
	Text     string  `json:"text"`
	Required bool    `json:"required,default"`
}

func (r *Rule) Defaults() { r.Required = true }

type Extraction struct {
	Issued     []string `json:"issued,default,omitempty"`
	Expires    []string `json:"expires,default,omitempty"`
	Period     []string `json:"period,default,omitempty"`
	Year       []string `json:"year,default,omitempty"`
	Identifier []string `json:"identifier,default,omitempty"`
}

type Kind struct {
	ID           string       `db:"id,key" json:"id"`
	Key          string       `db:"key" json:"key"`
	Name         string       `db:"name" json:"name"`
	Group        string       `db:"group_name" json:"group_name"`
	RecordTypes  []string     `db:"record_types" json:"record_types"`
	NamePattern  string       `db:"name_pattern" json:"name_pattern"`
	Validity     string       `db:"validity" json:"validity"`
	ValidityDays *uint32      `db:"validity_days" json:"validity_days"`
	Versioning   string       `db:"versioning" json:"versioning"`
	ByRoot       bool         `db:"owner_by_root" json:"owner_by_root"`
	Rules        []Rule       `db:"rules" json:"rules"`
	Extraction   Extraction   `db:"extraction" json:"extraction"`
	Position     int32        `db:"position" json:"position"`
	Active       bool         `db:"is_active" json:"is_active"`
	Expected     bool         `db:"is_expected" json:"is_expected"`
	WarnDays     uint32       `db:"warn_days" json:"warn_days"`
	PortalRoles  []string     `db:"portal_roles" json:"portal_roles"`
	Assignee     *string      `db:"request_assignee_field" json:"request_assignee_field"`
	Service      *string      `db:"request_service" json:"request_service"`
	Tracking     *string      `db:"tracking_field" json:"tracking_field"`
	UpdatedAt    clock.Moment `db:"updated_at" json:"-"`
}

type Written struct {
	_            payload.Strict
	Key          string      `json:"key"`
	Name         string      `json:"name"`
	Group        string      `json:"group_name"`
	RecordTypes  []string    `json:"record_types"`
	NamePattern  string      `json:"name_pattern"`
	Validity     string      `json:"validity"`
	ValidityDays *uint32     `json:"validity_days,omitempty"`
	Versioning   string      `json:"versioning"`
	ByRoot       bool        `json:"owner_by_root,default"`
	Rules        []Rule      `json:"rules,default,omitempty"`
	Extraction   *Extraction `json:"extraction,default,omitempty"`
	Position     int32       `json:"position,default"`
	Active       bool        `json:"is_active,default"`
	Expected     bool        `json:"is_expected,default"`
	WarnDays     uint32      `json:"warn_days,default"`
	PortalRoles  []string    `json:"portal_roles,default,omitempty"`
	Assignee     *string     `json:"request_assignee_field,omitempty"`
	Service      *string     `json:"request_service,omitempty"`
	Tracking     *string     `json:"tracking_field,omitempty"`
}

func (w *Written) Defaults() { w.Active, w.WarnDays = true, usualWarning }

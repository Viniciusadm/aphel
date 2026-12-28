package forms

import (
	"aphel/clock"
	"aphel/fault"
	"aphel/payload"
	"aphel/table"
)

const (
	formsTable       = "forms_forms"
	submissionsTable = "forms_submissions"
	publicForms      = "/api/v1/public/forms/forms"

	codeNotFound = "lead_form_not_found"
	codeInvalid  = "lead_form_invalid"

	fullName  = "name"
	honeypot  = "_aphel_hp"
	mostText  = 500
	mostArea  = 5000
	mostForms = 200
)

type fieldKind string

const (
	textField     fieldKind = "text"
	emailField    fieldKind = "email"
	phoneField    fieldKind = "phone"
	areaField     fieldKind = "textarea"
	selectField   fieldKind = "select"
	checkboxField fieldKind = "checkbox"
)

func (fieldKind) Choices() []string {
	return []string{string(textField), string(emailField), string(phoneField), string(areaField), string(selectField), string(checkboxField)}
}

func (k fieldKind) longest() int {
	if k == areaField {
		return mostArea
	}
	return mostText
}

type option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type formField struct {
	Key         string    `json:"key"`
	Label       string    `json:"label"`
	Kind        fieldKind `json:"kind"`
	Required    bool      `json:"required,default"`
	Placeholder *string   `json:"placeholder"`
	Options     []option  `json:"options,default"`
	Target      *string   `json:"target"`
}

type formDeal struct {
	PipelineID string  `json:"pipeline_id"`
	StageID    string  `json:"stage_id"`
	Title      string  `json:"title_template"`
	Amount     *string `json:"amount"`
}

type definition struct {
	Fields         []formField   `json:"fields,default"`
	Deal           *formDeal     `json:"deal"`
	TagID          *string       `json:"tag_id"`
	OwnerID        *payload.UUID `json:"owner_id"`
	Rule           *string       `json:"distribution_rule_id"`
	Source         *string       `json:"source"`
	SuccessMessage *string       `json:"success_message"`
	RedirectURL    *string       `json:"redirect_url"`
	Origins        []string      `json:"allowed_origins,default"`
	Dedupe         bool          `json:"dedupe_by_email,default"`
	SubmitLabel    *string       `json:"submit_label"`
	Appearance     *appearance   `json:"appearance,omitempty"`
}

type formRequest struct {
	Name       string        `json:"name"`
	Active     bool          `json:"is_active,default"`
	ActingUser *payload.UUID `json:"acting_user_id"`
	definition
}

func (r *formRequest) Defaults() { r.Active = true }

type previewRequest struct {
	PublicID *string `json:"public_id"`
	formRequest
}

func (r *previewRequest) Defaults() { r.Active = true }

type form struct {
	ID         string       `db:"id,key"`
	PublicID   string       `db:"public_id,audit"`
	Name       string       `db:"name,audit"`
	Active     bool         `db:"is_active,audit"`
	ActingUser *string      `db:"acting_user_id,audit"`
	Definition definition   `db:"definition,audit"`
	CreatedBy  string       `db:"created_by,fixed"`
	CreatedAt  clock.Moment `db:"created_at"`
	UpdatedAt  clock.Moment `db:"updated_at"`
}

var formRows = table.New[form](formsTable)

func (f *form) actor() string {
	if f.ActingUser != nil {
		return *f.ActingUser
	}
	return f.CreatedBy
}

func (f *form) path(suffix string) string { return publicForms + "/" + f.PublicID + suffix }

type shownForm struct {
	ID         string  `json:"id"`
	PublicID   string  `json:"public_id"`
	Name       string  `json:"name"`
	Active     bool    `json:"is_active"`
	ActingUser *string `json:"acting_user_id"`
	CreatedBy  string  `json:"created_by"`
	definition
	Accepted  int64         `json:"accepted_count"`
	Spam      int64         `json:"spam_count"`
	Failed    int64         `json:"failed_count"`
	LastAt    *clock.Moment `json:"last_submission_at"`
	PagePath  string        `json:"page_path"`
	EmbedPath string        `json:"embed_path"`
	CreatedAt clock.Moment  `json:"created_at"`
	UpdatedAt clock.Moment  `json:"updated_at"`
}

func (c *countedForm) shown() shownForm {
	return shownForm{
		ID: c.ID, PublicID: c.PublicID, Name: c.Name, Active: c.Active, ActingUser: c.ActingUser, CreatedBy: c.CreatedBy, definition: c.Definition,
		Accepted: c.accepted, Spam: c.spam, Failed: c.failed, LastAt: c.last,
		PagePath: c.path("/page"), EmbedPath: c.path("/embed.js"), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

type countedForm struct {
	form
	accepted int64
	spam     int64
	failed   int64
	last     *clock.Moment
}

type status string

const (
	accepted status = "accepted"
	spam     status = "spam"
	failed   status = "failed"
)

type submission struct {
	ID             string       `json:"id" db:"id,key"`
	FormID         string       `json:"form_id" db:"form_id,fixed"`
	Status         status       `json:"status" db:"status"`
	ContactID      *string      `json:"contact_id" db:"contact_id"`
	DealID         *string      `json:"deal_id" db:"deal_id"`
	ContactCreated bool         `json:"contact_created" db:"contact_created"`
	Data           any          `json:"data" db:"data"`
	IP             *string      `json:"ip_address" db:"ip_address"`
	Origin         *string      `json:"origin" db:"origin"`
	ErrorCode      *string      `json:"error_code" db:"error_code"`
	ErrorMessage   *string      `json:"error_message" db:"error_message"`
	CreatedAt      clock.Moment `json:"created_at" db:"created_at"`
}

var submissionRows = table.New[submission](submissionsTable)

func notFound() error { return fault.New(fault.NotFound, codeNotFound, "lead form not found") }

func coded(code, message string, problems fault.Problems) error {
	if len(problems) == 0 {
		return nil
	}
	refused := fault.Fields(message, problems...)
	refused.Code = code
	return refused
}

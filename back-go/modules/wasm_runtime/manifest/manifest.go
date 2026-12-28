package manifest

import (
	"aphel/payload"
	"aphel/record"
)

const (
	API             = 1
	CodeInvalid     = "plugin_manifest_invalid"
	EventPrefix     = "plugin."
	Everything      = "*"
	LongestSchema   = 16 << 10
	longestKey      = 32
	longestName     = 64
	longestText     = 240
	longestLabel    = 120
	longestObject   = 48
	longestHookName = 96
)

const (
	Saving     = "record.saving"
	Validating = "record.validating"
	Saved      = "record.saved"
	Deleting   = "record.deleting"
	Archiving  = "record.archiving"
	Committed  = "record.committed"
	Deleted    = "record.deleted"
	Restored   = "record.restored"
	Purged     = "record.purged"
)

var RecordHooks = []string{Saving, Validating, Saved, Deleting, Archiving, Committed, Deleted, Restored, Purged}

type Layer string

func (Layer) Choices() []string { return []string{"capability", "domain"} }

type Engine string

func (Engine) Choices() []string { return []string{"native", "wasm"} }

type Manifest struct {
	Key                string            `json:"key"`
	Name               string            `json:"name"`
	Version            string            `json:"version"`
	Description        *string           `json:"description"`
	API                uint32            `json:"api"`
	Layer              *Layer            `json:"layer"`
	Runtime            *Engine           `json:"runtime"`
	Provides           Provides          `json:"provides,default"`
	Uses               Uses              `json:"uses,default"`
	Contribute         []Contribution    `json:"contribute,default"`
	RequiresAphel      *string           `json:"requires_aphel"`
	Entities           []Entity          `json:"entities,default"`
	Fields             []ExtensionField  `json:"fields,default"`
	Hooks              Hooks             `json:"hooks,default"`
	Points             []Point           `json:"points,default"`
	Slots              []Slot            `json:"slots,default"`
	Events             []string          `json:"events,default"`
	Routes             []Route           `json:"routes,default"`
	Aliases            map[string]string `json:"aliases,default"`
	Settings           []Setting         `json:"settings,default"`
	Requires           []string          `json:"requires,default"`
	OptionalRequires   []string          `json:"optional_requires,default"`
	Permissions        []Permission      `json:"permissions,default"`
	HTTP               HTTP              `json:"http,default"`
	Schedules          []Schedule        `json:"schedules,default"`
	Actions            []Action          `json:"actions,default"`
	Emits              []Emit            `json:"emits,default"`
	Notifications      []Notification    `json:"notifications,default"`
	Widgets            []Widget          `json:"widgets,default"`
	Operations         []string          `json:"operations,default"`
	OptionalOperations []string          `json:"optional_operations,default"`
	RolePresets        []RolePreset      `json:"role_presets,default"`
	Privacy            Privacy           `json:"privacy,default"`
	Web                *Web              `json:"web"`
	Site               *Site             `json:"site"`
	Menu               Menu              `json:"menu,default"`
	UI                 *UI               `json:"ui"`
	SettingsPermission *string           `json:"settings_permission"`
	ManagedRecords     []ManagedRecord   `json:"managed_records,default"`
}

type Provides struct {
	_          payload.Strict
	Contracts  []string            `json:"contracts,default"`
	Operations []ProvidedOperation `json:"operations,default"`
}

type Effect string

const (
	Read     Effect = "read"
	Write    Effect = "write"
	External Effect = "external"
)

func (Effect) Choices() []string { return []string{"read", "write", "external"} }

type ProvidedOperation struct {
	_           payload.Strict
	Key         string  `json:"key"`
	Description string  `json:"description"`
	Effect      Effect  `json:"effect,default"`
	Permission  *string `json:"permission"`
	Idempotent  bool    `json:"idempotent,default"`
	AI          bool    `json:"ai,default"`
	Input       Schema  `json:"input_schema,default,omitempty"`
	Output      Schema  `json:"output_schema,default,omitempty"`
}

func (o *ProvidedOperation) Defaults() { o.Effect = Read }

type Contribution struct {
	_       payload.Strict
	Point   string  `json:"point"`
	Name    string  `json:"name"`
	Title   *string `json:"title"`
	Data    any     `json:"data,default"`
	Timeout *uint64 `json:"timeout_seconds"`
}

type Uses struct {
	_        payload.Strict
	Required []string `json:"required,default"`
	Optional []string `json:"optional,default"`
}

type Entity struct {
	Storage         Storage            `json:"storage,default"`
	Indexes         []Index            `json:"indexes,default"`
	References      []record.Reference `json:"references,default"`
	Traits          map[string]any     `json:"traits,default"`
	BulkFields      []string           `json:"bulk_fields,default"`
	Key             string             `json:"key"`
	Label           string             `json:"label"`
	LabelPlural     string             `json:"label_plural"`
	Description     *string            `json:"description"`
	Icon            *string            `json:"icon"`
	OwnerEnabled    bool               `json:"owner_enabled,default"`
	PermissionScope *string            `json:"permission_scope"`
	Follows         *string            `json:"follows,omitempty"`
	Needs           []string           `json:"needs,default,omitempty"`
	Internal        bool               `json:"internal,default"`
	Extensible      bool               `json:"extensible,default"`
	TitleField      *string            `json:"title_field"`
	Fields          []Field            `json:"fields,default"`
	Relations       []Relation         `json:"relations,default"`
}

func (e *Entity) Defaults() { e.Storage, e.OwnerEnabled = Storage(record.Dynamic), true }

type Storage record.Storage

func (Storage) Choices() []string { return []string{"table", "managed", "dynamic"} }

type Index struct {
	Key    string   `json:"key"`
	Fields []string `json:"fields"`
	Unique bool     `json:"unique,default"`
}

type Relation struct {
	_     payload.Strict
	Key   string `json:"key"`
	Field string `json:"field"`
}

type Field struct {
	Key          string   `json:"key"`
	Label        string   `json:"label"`
	Type         string   `json:"type"`
	Required     bool     `json:"required,default"`
	Searchable   bool     `json:"searchable,default"`
	Unique       bool     `json:"unique,default"`
	Personal     bool     `json:"personal,default"`
	Sensitive    bool     `json:"sensitive,default"`
	Min          any      `json:"min,default"`
	Max          any      `json:"max,default"`
	Decimals     *uint32  `json:"decimals"`
	MaxLength    *uint32  `json:"max_length"`
	Pattern      *string  `json:"pattern"`
	Mask         *string  `json:"mask"`
	Currency     *string  `json:"currency"`
	Default      any      `json:"default,default"`
	Target       *string  `json:"target"`
	ReadOnly     bool     `json:"read_only,default"`
	Writers      []string `json:"writers,default,omitempty"`
	PublishedBy  *string  `json:"published_by,omitempty"`
	Translatable bool     `json:"translatable,default,omitempty"`
	TitleCode    bool     `json:"title_code,default,omitempty"`
	Options      []Option `json:"options,default"`

	TranslationOf string `json:"-"`
}

type Option struct {
	Value string  `json:"value"`
	Label string  `json:"label"`
	Color *string `json:"color"`
}

type ExtensionField struct {
	RecordType string `json:"record_type"`
	Field
}

type Hooks struct {
	_         payload.Strict
	Subscribe []Subscription `json:"subscribe,default"`
	Declare   []DeclaredHook `json:"declare,default"`
}

type Subscription struct {
	Hook        string   `json:"hook"`
	RecordTypes []string `json:"record_types"`
	Priority    int32    `json:"priority,default"`
}

func (s *Subscription) Defaults() { s.Priority = 50 }

type DeclaredHook struct {
	_           payload.Strict
	Key         string `json:"key"`
	Description string `json:"description"`
	Kind        string `json:"kind,default"`
	RecordType  string `json:"record_type,default"`
	Input       Schema `json:"input_schema,default,omitempty"`
	Output      Schema `json:"output_schema,default,omitempty"`
}

func (d *DeclaredHook) Defaults() { d.Kind, d.RecordType = "action", Everything }

type Point struct {
	_           payload.Strict
	Key         string `json:"key"`
	Description string `json:"description"`
	Data        Schema `json:"data_schema,default,omitempty"`
	Input       Schema `json:"input_schema,default,omitempty"`
	Output      Schema `json:"output_schema,default,omitempty"`
	Backend     bool   `json:"backend,default"`
}

func (p *Point) Defaults() { p.Backend = true }

type Slot struct {
	_           payload.Strict
	Key         string `json:"key"`
	Description string `json:"description"`
}

type Route struct {
	Method         string   `json:"method"`
	Path           string   `json:"path"`
	Permission     *string  `json:"permission"`
	Public         bool     `json:"public,default"`
	Site           bool     `json:"site,default"`
	ForwardHeaders []string `json:"forward_headers,default"`
}

type Permission struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description *string  `json:"description"`
	GrantTo     []string `json:"grant_to,default"`
	Area        *string  `json:"area"`
	Replaces    []string `json:"replaces,default"`
	Follows     []string `json:"follows,default"`
	Needs       []string `json:"needs,default"`
}

type HTTP struct {
	AllowedHosts       []string `json:"allowed_hosts,default"`
	CertificateOrigins []string `json:"certificate_origins,default"`
	SettingHosts       []string `json:"setting_hosts,default"`
}

type Schedule struct {
	Name string `json:"name"`
	Cron string `json:"cron"`
}

type Action struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description *string  `json:"description"`
	RecordTypes []string `json:"record_types,default"`
	Inputs      []Input  `json:"inputs,default"`
	RetrySafe   bool     `json:"retry_safe,default"`
}

type Input struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"type,default"`
	Required bool     `json:"required,default"`
	Options  []string `json:"options,default"`
}

func (i *Input) Defaults() { i.Kind = "text" }

type Emit struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Description *string  `json:"description"`
	RecordTypes []string `json:"record_types,default"`
}

type Notification struct {
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	Description  *string  `json:"description"`
	Channels     []string `json:"channels,default"`
	EmailDefault bool     `json:"email_default,default"`
	PushDefault  bool     `json:"push_default,default"`
}

func (n *Notification) Defaults() { n.Channels = append([]string{}, Channels...) }

type Widget struct {
	Name            string  `json:"name"`
	Title           string  `json:"title"`
	Category        string  `json:"category,default"`
	Permission      *string `json:"permission"`
	Size            string  `json:"size,default"`
	UsesPeriod      bool    `json:"uses_period,default"`
	DefaultSettings any     `json:"default_settings,default"`
}

func (w *Widget) Defaults() {
	w.Category, w.Size, w.UsesPeriod, w.DefaultSettings = "plugins", "medium", true, map[string]any{}
}

type RolePreset struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description *string  `json:"description"`
	Permissions []string `json:"permissions,default"`
	Scope       string   `json:"scope,default"`
	Home        *string  `json:"home"`
}

func (p *RolePreset) Defaults() { p.Scope = "organization" }

type Privacy struct {
	SubjectData bool `json:"subject_data,default"`
}

type Web struct {
	Entry  string  `json:"entry,default"`
	Style  *string `json:"style"`
	Public *string `json:"public"`
}

func (w *Web) Defaults() { w.Entry = "web/index.js" }

type Menu struct {
	_           payload.Strict
	Flat        bool    `json:"flat,default"`
	OwnEntities *string `json:"own_entities"`
}

type Audience string

const (
	Anyone Audience = "anyone"
	Owner  Audience = "owner"
)

func (Audience) Choices() []string { return []string{"anyone", "owner"} }

type ManagedRecord struct {
	_          payload.Strict
	RecordType string   `json:"record_type"`
	WhenField  *string  `json:"when_field,omitempty"`
	Create     Audience `json:"create,default"`
	Delete     Audience `json:"delete,default"`
	Archive    Audience `json:"archive,default"`
	Fields     []string `json:"fields,default"`
}

func (m *ManagedRecord) Defaults() { m.Create, m.Delete, m.Archive = Anyone, Anyone, Anyone }

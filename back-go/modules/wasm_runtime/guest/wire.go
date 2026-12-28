package guest

import (
	"aphel/access"
	"aphel/change"
	"aphel/modules/wasm_runtime/bundle"
)

const (
	userKind       = "user"
	tokenKind      = "api-token"
	automationKind = "automation"
	pluginKind     = "plugin"
	systemKind     = "system"
	anonymousKind  = "anonymous"
)

type Pair [2]string

type Actor struct {
	Kind   string  `json:"kind"`
	ID     *string `json:"id"`
	UserID *string `json:"user_id"`
}

var Anonymous = Actor{Kind: anonymousKind}

func ActorOf(actor change.Actor) Actor {
	kinds := map[string]string{"user": userKind, "api_token": tokenKind, "automation": automationKind, "system": systemKind}
	kind, known := kinds[actor.Kind]
	if !known {
		kind = pluginKind
	}
	described := Actor{Kind: kind, ID: actor.ID}
	if kind == userKind {
		described.UserID = actor.ID
	}
	return described
}

func ActorIn(scope *access.Scope) Actor {
	described := ActorOf(change.ActorOf(scope))
	if !scope.IsSystem() && scope.Plugin() == "" {
		described.UserID = &scope.UserID
	}
	return described
}

type Change struct {
	Field string `json:"field"`
	Old   string `json:"old_json"`
	New   string `json:"new_json"`
}

type HookCall struct {
	Hook       string   `json:"hook"`
	RecordType string   `json:"record_type"`
	RecordID   string   `json:"record_id"`
	Mode       *string  `json:"mode"`
	Actor      Actor    `json:"actor"`
	Changes    []Change `json:"changes"`
	Values     string   `json:"values_json"`
	Custom     string   `json:"custom_fields_json"`
}

type HookOutcome struct {
	Values string `json:"values_json"`
	Custom string `json:"custom_fields_json"`
}

type Event struct {
	ID         string  `json:"id"`
	Type       string  `json:"event_type"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
	Actor      Actor   `json:"actor"`
	OccurredAt string  `json:"occurred_at"`
	Payload    string  `json:"payload_json"`
}

type Customer struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Name     string `json:"name"`
	Verified bool   `json:"email_verified"`
}

type Request struct {
	Method   string    `json:"method"`
	Path     string    `json:"path"`
	Route    string    `json:"route"`
	Params   []Pair    `json:"params"`
	Query    []Pair    `json:"query"`
	Headers  []Pair    `json:"headers"`
	Body     string    `json:"body_json"`
	Raw      []byte    `json:"body_raw"`
	Actor    Actor     `json:"actor"`
	Customer *Customer `json:"customer"`
}

type Response struct {
	Status  int    `json:"status"`
	Body    string `json:"body_json"`
	Headers []Pair `json:"headers"`
}

type ListQuery struct {
	Filter  *string `json:"filter_json"`
	Sort    *string `json:"sort"`
	Search  *string `json:"search"`
	Page    *uint32 `json:"page"`
	PerPage *uint32 `json:"per_page"`
}

type Page struct {
	Records []string `json:"records_json"`
	Total   int      `json:"total"`
}

type Mutation struct {
	RecordType string  `json:"record_type"`
	ID         *string `json:"id"`
	Expected   *string `json:"expected_updated_at"`
	Values     string  `json:"values_json"`
}

type ActionCall struct {
	Name         string `json:"name"`
	Input        string `json:"input_json"`
	RecordType   string `json:"record_type"`
	RecordID     string `json:"record_id"`
	Record       string `json:"record_json"`
	AutomationID string `json:"automation_id"`
	RunID        string `json:"run_id"`
	Actor        Actor  `json:"actor"`
}

type Notification struct {
	Kind       string  `json:"kind"`
	Recipient  string  `json:"recipient_user_id"`
	Title      string  `json:"title"`
	Body       *string `json:"body"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
	Link       *string `json:"link"`
	Data       string  `json:"data_json"`
	DedupeKey  *string `json:"dedupe_key"`
}

type WidgetRequest struct {
	Settings string `json:"settings_json"`
	From     string `json:"period_from"`
	To       string `json:"period_to"`
	Timezone string `json:"timezone"`
	Actor    Actor  `json:"actor"`
}

type Signature = bundle.Signature

type HTTPRequest struct {
	ClientIdentity *string `json:"client_identity"`
	Authentication *string `json:"authentication"`
	Method         string  `json:"method"`
	URL            string  `json:"url"`
	Headers        []Pair  `json:"headers"`
	Body           []byte  `json:"body"`
}

type HTTPResponse struct {
	Status  int    `json:"status"`
	Headers []Pair `json:"headers"`
	Body    []byte `json:"body"`
}

type Contribution struct {
	Plugin string  `json:"plugin"`
	Name   string  `json:"name"`
	Title  *string `json:"title"`
	Data   string  `json:"data_json"`
}

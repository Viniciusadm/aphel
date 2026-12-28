package outgoing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/auth"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/outbound"
	"aphel/payload"
	"aphel/secrets"
	"aphel/tenant"
)

const (
	endpointType = "webhooks.webhook_endpoint"
	deliveryType = "webhooks.webhook_delivery"
	secretOwner  = "webhook_endpoint"
	secretName   = "signing_secret"
	secretPrefix = "whsec_"
	everyEvent   = "*"

	codeNotFound         = "webhook_endpoint_not_found"
	codeDeliveryNotFound = "webhook_delivery_not_found"
	codeNotAllowed       = "webhook_url_not_allowed"
	codeDisabled         = "webhook_endpoint_disabled"
	codeLimit            = "too_many_webhook_endpoints"
	invalidEndpoint      = "invalid webhook endpoint"

	mostEndpoints      = 20
	longestURL         = 2048
	longestDescription = 255
)

type moment struct{ clock.Moment }

func (m moment) MarshalJSON() ([]byte, error) { return []byte(`"` + clock.Millis(m.Time) + `"`), nil }

func now() moment { return moment{clock.Moment{Time: clock.Now()}} }

type reason string

const (
	manual   reason = "manual"
	failures reason = "failures"
)

type Endpoint struct {
	ID             string   `db:"id,key" json:"id"`
	URL            string   `db:"url,audit" json:"url"`
	Description    *string  `db:"description,audit" json:"description"`
	Events         []string `db:"events,audit" json:"events"`
	Active         bool     `db:"is_active,audit" json:"is_active"`
	Reason         *reason  `db:"disabled_reason" json:"disabled_reason"`
	DisabledAt     *moment  `db:"disabled_at" json:"disabled_at"`
	Failures       int      `db:"consecutive_failures" json:"consecutive_failures"`
	Configured     bool     `json:"secret_configured"`
	LastDeliveryAt *moment  `db:"last_delivery_at,fixed" json:"last_delivery_at"`
	LastSuccessAt  *moment  `db:"last_success_at,fixed" json:"last_success_at"`
	CreatedBy      *string  `db:"created_by,fixed" json:"created_by"`
	CreatedByName  *string  `db:"created_by_name" read:"(SELECT display_name FROM users WHERE users.id = webhook_endpoints.created_by)" json:"created_by_name"`
	CreatedAt      moment   `db:"created_at" json:"created_at"`
	UpdatedAt      moment   `db:"updated_at" json:"updated_at"`
}

type withSecret struct {
	*Endpoint
	Secret string `json:"signing_secret"`
}

type createRequest struct {
	payload.Strict
	URL         string   `json:"url"`
	Description *string  `json:"description"`
	Events      []string `json:"events"`
	Active      *bool    `json:"is_active"`
}

type updateRequest struct {
	payload.Strict
	URL         *string                  `json:"url"`
	Description payload.Optional[string] `json:"description"`
	Events      *[]string                `json:"events"`
	Active      *bool                    `json:"is_active"`
}

func missing() error {
	return fault.New(fault.NotFound, codeNotFound, "webhook endpoint was not found")
}

func (e *Endpoint) wants(event string) bool {
	return slices.Contains(e.Events, everyEvent) || slices.Contains(e.Events, event)
}

func (e *Endpoint) secretKey() secrets.Key {
	return secrets.Key{OwnerType: secretOwner, OwnerID: e.ID, Name: secretName}
}

func (e *Endpoint) ref() *change.Ref { return &change.Ref{Type: endpointType, ID: e.ID} }

func mark(ctx context.Context, endpoints ...*Endpoint) error {
	if len(endpoints) == 0 {
		return nil
	}
	ids := make([]string, len(endpoints))
	for index, endpoint := range endpoints {
		ids[index] = endpoint.ID
	}
	configured, err := secrets.Configured(ctx, secretOwner, ids...)
	for _, endpoint := range endpoints {
		endpoint.Configured = slices.Contains(configured, endpoint.secretKey())
	}
	return err
}

func list(ctx context.Context) ([]Endpoint, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	found, err := allEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	shown := make([]*Endpoint, len(found))
	for index := range found {
		shown[index] = &found[index]
	}
	return found, mark(ctx, shown...)
}

func load(ctx context.Context, written string) (*Endpoint, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing()
	}
	found, err := findEndpoint(ctx, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func get(ctx context.Context, id string) (*Endpoint, error) {
	found, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	return found, mark(ctx, found)
}

func (e *Endpoint) describe(written *string, problems *fault.Problems) {
	e.Description = nil
	if tidy := httpapi.Trimmed(written); tidy != "" {
		e.Description = &tidy
	}
	if e.Description != nil && utf8.RuneCountInString(*e.Description) > longestDescription {
		problems.Check("description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
}

func (e *Endpoint) subscribe(ctx context.Context, written []string, problems *fault.Problems) error {
	chosen := []string{}
	for _, event := range written {
		event = strings.TrimSpace(event)
		if event != everyEvent {
			_, known, err := module.FindPublicEvent(ctx, event)
			if err != nil {
				return err
			}
			if !known {
				problems.Check("events", event+" is not a public event type; see GET /api/v1/events/catalog")
				continue
			}
		}
		if !slices.Contains(chosen, event) {
			chosen = append(chosen, event)
		}
	}
	if len(written) == 0 {
		problems.Check("events", `must list at least one event type or "*" for all`)
	}
	if e.Events = chosen; slices.Contains(chosen, everyEvent) {
		e.Events = []string{everyEvent}
	}
	return nil
}

func (e *Endpoint) point(ctx context.Context, written string) error {
	e.URL = strings.TrimSpace(written)
	if e.URL == "" || len(e.URL) > longestURL {
		return fault.Field(invalidEndpoint, "url", fmt.Sprintf("must have between 1 and %d characters", longestURL))
	}
	policy, err := outbound.Current(ctx)
	if err != nil {
		return err
	}
	err = policy.Check(ctx, e.URL)
	var refused *outbound.Rejection
	if !errors.As(err, &refused) {
		return err
	}
	problem := fault.Field(invalidEndpoint, "url", refused.Message)
	if refused.NotAllowed {
		problem.Code, problem.Message = codeNotAllowed, "the webhook URL points to an address that is not allowed"
	}
	return problem
}

func (e *Endpoint) turn(active bool, at moment) {
	if e.Active == active {
		return
	}
	if e.Active = active; active {
		e.Reason, e.DisabledAt, e.Failures = nil, nil, 0
		return
	}
	stopped := manual
	e.Reason, e.DisabledAt = &stopped, &at
}

func newSecret() string {
	written, _ := auth.IssueToken()
	return secretPrefix + written
}

func create(ctx context.Context, request createRequest) (*withSecret, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.SettingsManage); err != nil {
		return nil, err
	}
	at := now()
	added := &Endpoint{ID: clock.NewID(), Active: true, Configured: true, CreatedBy: &scope.UserID, CreatedAt: at, UpdatedAt: at}
	added.turn(request.Active == nil || *request.Active, at)
	var problems fault.Problems
	added.describe(request.Description, &problems)
	if err := added.subscribe(ctx, request.Events, &problems); err != nil {
		return nil, err
	}
	if err := problems.Failure(invalidEndpoint); err != nil {
		return nil, err
	}
	if err := added.point(ctx, request.URL); err != nil {
		return nil, err
	}
	if total, err := countEndpoints(ctx); err != nil {
		return nil, err
	} else if total >= mostEndpoints {
		return nil, fault.Newf(fault.Validation, codeLimit, "an organization can have at most %d webhook endpoints", mostEndpoints)
	}
	secret := newSecret()
	return &withSecret{added, secret}, added.save(ctx, "created", endpointRows.Changes(nil, added), func(tx *database.Tx) error {
		if err := endpointRows.Insert(ctx, tx, added); err != nil {
			return err
		}
		return secrets.Store(ctx, tx, added.secretKey(), secret)
	})
}

func update(ctx context.Context, id string, request updateRequest, expected *time.Time) (*Endpoint, error) {
	current, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	next, at := *current, now()
	var problems fault.Problems
	if request.Description.Set {
		next.describe(request.Description.Value, &problems)
	}
	if request.Events != nil {
		if err := next.subscribe(ctx, *request.Events, &problems); err != nil {
			return nil, err
		}
	}
	if err := problems.Failure(invalidEndpoint); err != nil {
		return nil, err
	}
	if request.URL != nil {
		if err := next.point(ctx, *request.URL); err != nil {
			return nil, err
		}
	}
	if request.Active != nil {
		next.turn(*request.Active, at)
	}
	changes := endpointRows.Changes(current, &next)
	if len(changes) > 0 {
		next.UpdatedAt = at
		if err := next.save(ctx, "updated", changes, func(tx *database.Tx) error { return endpointRows.Update(ctx, tx, &next) }); err != nil {
			return nil, err
		}
	}
	return &next, mark(ctx, &next)
}

func remove(ctx context.Context, id string) error {
	current, err := load(ctx, id)
	if err != nil {
		return err
	}
	return current.save(ctx, "deleted", endpointRows.Changes(current, nil), func(tx *database.Tx) error {
		if err := secrets.RemoveOwner(ctx, tx, secretOwner, current.ID); err != nil {
			return err
		}
		return endpointRows.Delete(ctx, tx, current)
	})
}

func rotate(ctx context.Context, id string) (*withSecret, error) {
	current, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	secret := newSecret()
	current.UpdatedAt, current.Configured = now(), true
	return &withSecret{current, secret}, current.save(ctx, "secret_rotated", []change.Field{change.Redacted(secretName)}, func(tx *database.Tx) error {
		if err := secrets.Store(ctx, tx, current.secretKey(), secret); err != nil {
			return err
		}
		return endpointRows.Update(ctx, tx, current)
	})
}

func (e *Endpoint) save(ctx context.Context, verb string, changes []change.Field, write func(*database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(tx *database.Tx) error {
		if err := write(tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: e.ref(), Type: "webhook_endpoint." + verb, Changes: changes,
			Payload: map[string]any{"url": e.URL, "events": e.Events, "is_active": e.Active},
		})
	})
}

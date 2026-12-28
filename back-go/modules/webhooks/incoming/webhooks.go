package incoming

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/auth"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/webhooks"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/secrets"
	"aphel/tenant"
)

const (
	recordType  = "webhooks.incoming_webhook"
	secretOwner = "incoming_webhook"
	secretName  = "signing_secret"
	hooksPath   = "/api/v1/hooks/"

	codeNotFound        = "incoming_webhook_not_found"
	codeRequestNotFound = "incoming_webhook_request_not_found"
	codeLimit           = "too_many_incoming_webhooks"

	tokenPrefix        = "whk_"
	secretPrefix       = "whsec_"
	shownToken         = 12
	mostWebhooks       = 50
	longestName        = 100
	longestDescription = 500
)

type Webhook struct {
	ID             string                   `db:"id,key" json:"id"`
	Name           string                   `db:"name,audit" json:"name"`
	Description    *string                  `db:"description,audit" json:"description"`
	TokenPrefix    string                   `db:"token_prefix,fixed" json:"token_prefix"`
	TokenHash      string                   `db:"token_hash,fixed" json:"-"`
	Active         bool                     `db:"is_active,audit" json:"is_active"`
	Signed         bool                     `db:"signature_required,audit" json:"secret_configured"`
	Tolerance      int                      `db:"signature_tolerance_seconds,audit" json:"signature_tolerance_seconds"`
	Actions        []webhooks.WebhookAction `db:"actions,audit" json:"actions"`
	CreatedBy      string                   `db:"created_by,fixed" json:"created_by"`
	CreatedByName  *string                  `db:"created_by_name" read:"(SELECT display_name FROM users WHERE users.id = incoming_webhooks.created_by)" json:"created_by_name"`
	LastReceivedAt *clock.Moment            `db:"last_received_at,fixed" json:"last_received_at"`
	CreatedAt      clock.Moment             `db:"created_at" json:"created_at"`
	UpdatedAt      clock.Moment             `db:"updated_at" json:"updated_at"`
}

type issued struct {
	*Webhook
	Token  *string `json:"token"`
	Path   *string `json:"path"`
	Secret *string `json:"signing_secret"`
}

type createRequest struct {
	payload.Strict
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Active      *bool   `json:"is_active"`
	Actions     []any   `json:"actions,default"`
	Tolerance   *uint32 `json:"signature_tolerance_seconds"`
	Sign        bool    `json:"generate_signing_secret,default"`
}

type updateRequest struct {
	payload.Strict
	Name        *string                  `json:"name"`
	Description payload.Optional[string] `json:"description"`
	Active      *bool                    `json:"is_active"`
	Actions     *[]any                   `json:"actions"`
	Tolerance   *uint32                  `json:"signature_tolerance_seconds"`
}

func missing() error {
	return fault.New(fault.NotFound, codeNotFound, "incoming webhook was not found")
}

func manages(ctx context.Context) error { return access.Require(ctx, access.SettingsManage) }

func list(ctx context.Context) ([]Webhook, error) {
	if err := manages(ctx); err != nil {
		return nil, err
	}
	return allWebhooks(ctx)
}

func get(ctx context.Context, written string) (*Webhook, error) {
	if err := manages(ctx); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing()
	}
	return reload(ctx, id)
}

func reload(ctx context.Context, id string) (*Webhook, error) {
	found, err := findWebhook(ctx, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func Exists(ctx context.Context, id string) (bool, error) {
	_, err := get(ctx, id)
	return module.Exists(err)
}

func (w *Webhook) rename(name string, problems *fault.Problems) {
	w.Name = strings.TrimSpace(name)
	if length := utf8.RuneCountInString(w.Name); length == 0 || length > longestName {
		problems.Check("name", fmt.Sprintf("must have between 1 and %d characters", longestName))
	}
}

func (w *Webhook) describe(written *string, problems *fault.Problems) {
	w.Description = tidy(written)
	if w.Description != nil && utf8.RuneCountInString(*w.Description) > longestDescription {
		problems.Check("description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
}

func (w *Webhook) tolerate(seconds uint32, problems *fault.Problems) {
	w.Tolerance = int(seconds)
	if seconds < shortestTolerance || seconds > longestTolerance {
		problems.Check("signature_tolerance_seconds", fmt.Sprintf("must be between %d and %d", shortestTolerance, longestTolerance))
	}
}

func (w *Webhook) issueToken() string {
	written, _ := auth.IssueToken()
	token := tokenPrefix + written
	w.TokenPrefix, w.TokenHash = token[:shownToken], auth.TokenDigest(token)
	return token
}

func issueSecret() string {
	written, _ := auth.IssueToken()
	return secretPrefix + written
}

func (w *Webhook) secretKey() secrets.Key {
	return secrets.Key{OwnerType: secretOwner, OwnerID: w.ID, Name: secretName}
}

func (w *Webhook) withToken(token string, secret *string) *issued {
	path := hooksPath + token
	return &issued{w, &token, &path, secret}
}

func create(ctx context.Context, request createRequest) (*issued, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.SettingsManage); err != nil {
		return nil, err
	}
	now := clock.Moment{Time: clock.Now()}
	added := &Webhook{ID: clock.NewID(), Active: request.Active == nil || *request.Active, Signed: request.Sign, CreatedBy: scope.UserID, CreatedAt: now, UpdatedAt: now}
	var problems fault.Problems
	added.rename(request.Name, &problems)
	added.describe(request.Description, &problems)
	tolerance := uint32(usualTolerance)
	if request.Tolerance != nil {
		tolerance = *request.Tolerance
	}
	added.tolerate(tolerance, &problems)
	if added.Actions, err = checkActions(ctx, request.Actions, &problems); err != nil {
		return nil, err
	}
	if err := problems.Failure("invalid incoming webhook"); err != nil {
		return nil, err
	}
	if total, err := countWebhooks(ctx); err != nil {
		return nil, err
	} else if total >= mostWebhooks {
		return nil, fault.Newf(fault.Validation, codeLimit, "an organization can have at most %d incoming webhooks", mostWebhooks)
	}
	token := added.issueToken()
	var secret *string
	if request.Sign {
		written := issueSecret()
		secret = &written
	}
	err = added.save(ctx, "created", webhookRows.Changes(nil, added), func(tx *database.Tx) error {
		if err := webhookRows.Insert(ctx, tx, added); err != nil || secret == nil {
			return err
		}
		return secrets.Store(ctx, tx, added.secretKey(), *secret)
	})
	if err != nil {
		return nil, err
	}
	saved, err := reload(ctx, added.ID)
	return saved.withToken(token, secret), err
}

func update(ctx context.Context, id string, request updateRequest, expected *time.Time) (*Webhook, error) {
	current, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	next := *current
	var problems fault.Problems
	if request.Name != nil {
		next.rename(*request.Name, &problems)
	}
	if request.Description.Set {
		next.describe(request.Description.Value, &problems)
	}
	if request.Active != nil {
		next.Active = *request.Active
	}
	if request.Tolerance != nil {
		next.tolerate(*request.Tolerance, &problems)
	}
	if request.Actions != nil {
		if next.Actions, err = checkActions(ctx, *request.Actions, &problems); err != nil {
			return nil, err
		}
	}
	if err := problems.Failure("invalid incoming webhook"); err != nil {
		return nil, err
	}
	changes, err := change.Between(current.audited(), next.audited())
	if err != nil || len(changes) == 0 {
		return current, err
	}
	return next.rewrite(ctx, "updated", changes, nil)
}

func (w *Webhook) audited() map[string]any {
	return map[string]any{
		"name": w.Name, "description": w.Description, "is_active": w.Active, "signature_required": w.Signed,
		"signature_tolerance_seconds": w.Tolerance, "actions": w.Actions,
	}
}

func (w *Webhook) rewrite(ctx context.Context, verb string, changes []change.Field, before func(*database.Tx) error) (*Webhook, error) {
	w.UpdatedAt = clock.Moment{Time: clock.Now()}
	return w, w.save(ctx, verb, changes, func(tx *database.Tx) error {
		if before != nil {
			if err := before(tx); err != nil {
				return err
			}
		}
		return webhookRows.Update(ctx, tx, w)
	})
}

func remove(ctx context.Context, id string) error {
	current, err := get(ctx, id)
	if err != nil {
		return err
	}
	return current.save(ctx, "deleted", webhookRows.Changes(current, nil), func(tx *database.Tx) error {
		if err := secrets.RemoveOwner(ctx, tx, secretOwner, current.ID); err != nil {
			return err
		}
		return webhookRows.Delete(ctx, tx, current)
	})
}

func regenerate(ctx context.Context, id string) (*issued, error) {
	current, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	previous := current.TokenPrefix
	token := current.issueToken()
	current.UpdatedAt = clock.Moment{Time: clock.Now()}
	changes := []change.Field{{Field: "token_prefix", Old: previous, New: current.TokenPrefix}}
	return current.withToken(token, nil), current.save(ctx, "token_regenerated", changes, func(tx *database.Tx) error {
		return replaceToken(ctx, tx, current)
	})
}

func rotateSecret(ctx context.Context, id string) (*issued, error) {
	current, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	secret := issueSecret()
	current.Signed = true
	saved, err := current.rewrite(ctx, "signing_secret_rotated", []change.Field{change.Redacted(secretName)}, func(tx *database.Tx) error {
		return secrets.Store(ctx, tx, current.secretKey(), secret)
	})
	return &issued{Webhook: saved, Secret: &secret}, err
}

func removeSecret(ctx context.Context, id string) error {
	current, err := get(ctx, id)
	if err != nil || !current.Signed {
		return err
	}
	current.Signed = false
	changes := []change.Field{{Field: "signature_required", Old: true, New: false}}
	_, err = current.rewrite(ctx, "signing_secret_removed", changes, func(tx *database.Tx) error {
		return secrets.Remove(ctx, tx, current.secretKey())
	})
	return err
}

func (w *Webhook) save(ctx context.Context, verb string, changes []change.Field, write func(*database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(tx *database.Tx) error {
		if err := write(tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: recordType, ID: w.ID}, Type: "incoming_webhook." + verb, Changes: changes,
			Payload: map[string]any{"name": w.Name, "is_active": w.Active, "signature_required": w.Signed},
		})
	})
}

func tidy(written *string) *string {
	if trimmed := httpapi.Trimmed(written); trimmed != "" {
		return &trimmed
	}
	return nil
}

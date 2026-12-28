package identity

import (
	"cmp"
	"context"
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
	"aphel/module"
	"aphel/payload"
	"aphel/table"
	"aphel/tenant"
)

const (
	longestTokenName = 100
	mostTokenScopes  = 100
	mostTokens       = 50

	tokenCreated = "api_token_created"
	tokenRevoked = "api_token_revoked"
	pairingVerb  = "pairing_issued"
	pairedVerb   = "paired"
	createdVerb  = "created"
	revokedVerb  = "revoked"
)

type Credential struct {
	ID          string        `json:"id" db:"id,key"`
	Kind        string        `json:"-" db:"kind,fixed"`
	Name        string        `json:"name" db:"name,fixed"`
	Prefix      string        `json:"token_prefix" db:"token_prefix,fixed"`
	Scopes      []string      `json:"scopes" db:"scopes,fixed"`
	CreatedBy   string        `json:"created_by" db:"created_by,fixed"`
	CreatorName *string       `json:"created_by_name" db:"created_by_name" read:"(SELECT u.display_name FROM users u WHERE u.id = api_tokens.created_by)"`
	Expires     *clock.Moment `json:"expires_at" db:"expires_at,fixed"`
	LastUsed    *clock.Moment `json:"last_used_at" db:"last_used_at,fixed"`
	LastIP      *string       `json:"last_used_ip" db:"last_used_ip,fixed"`
	Revoked     *clock.Moment `json:"revoked_at" db:"revoked_at"`
	Pairing     *clock.Moment `json:"pairing_expires_at" db:"pairing_expires_at"`
	CreatedAt   clock.Moment  `json:"created_at" db:"created_at"`
	Digest      string        `json:"-" db:"token_hash"`
	CodeDigest  *string       `json:"-" db:"pairing_code_hash"`
}

type CreateTokenRequest struct {
	_       payload.Strict
	Name    string     `json:"name"`
	Scopes  []string   `json:"scopes"`
	Expires *time.Time `json:"expires_at"`
}

type createdToken struct {
	Credential
	Secret string `json:"secret"`
}

type scopeAnswer struct {
	Scope    string `json:"scope"`
	Resource string `json:"resource"`
	Access   string `json:"access"`
}

var credentials = &crud.Resource[Credential]{
	Table: table.New[Credential]("api_tokens"),
	Type:  "api_token",
	Event: "api_token",
	Payload: func(token *Credential) any {
		return map[string]any{"name": token.Name, "prefix": token.Prefix, "scopes": token.Scopes, "created_by": token.CreatedBy}
	},
}

func compareScopes(left, right string) int {
	resource, action, _ := strings.Cut(left, ":")
	otherResource, otherAction, _ := strings.Cut(right, ":")
	return cmp.Or(cmp.Compare(resource, otherResource), cmp.Compare(action, otherAction))
}

func heldScopes(ctx context.Context) (held []string, known map[string]bool, err error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	known = map[string]bool{}
	for _, definition := range app.Catalog() {
		known[definition.Permission.TokenScope()] = true
	}
	for _, definition := range slices.Concat(app.Catalog(), scope.Extension) {
		if scope.Has(definition.Permission) {
			held = append(held, definition.Permission.TokenScope())
		}
	}
	for _, grant := range scope.Grants(nil) {
		if written := grant.Permission.TokenScope(); app.Custom(resourceOf(written)) {
			held = append(held, written)
		}
	}
	slices.SortFunc(held, compareScopes)
	return slices.Compact(held), known, nil
}

func resourceOf(scope string) string {
	resource, _, _ := strings.Cut(scope, ":")
	return resource
}

func availableScopes(ctx context.Context) ([]scopeAnswer, error) {
	held, _, err := heldScopes(ctx)
	answers := []scopeAnswer{}
	for _, scope := range held {
		resource, action, _ := strings.Cut(scope, ":")
		answers = append(answers, scopeAnswer{scope, resource, action})
	}
	return answers, err
}

func tidyScopes(ctx context.Context, written []string, problems *fault.Problems) ([]string, error) {
	held, known, err := heldScopes(ctx)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scopes := make([]string, len(written))
	valid := len(written) > 0
	for index, scope := range written {
		scopes[index] = strings.TrimSpace(scope)
		resource, action, _ := strings.Cut(scopes[index], ":")
		custom := app.Custom(resource) && (action == "read" || action == "write")
		valid = valid && (custom || known[scopes[index]])
	}
	slices.SortFunc(scopes, compareScopes)
	scopes = slices.Compact(scopes)
	if !valid || len(scopes) > mostTokenScopes {
		problems.Check("scopes", "must be a non-empty list of known scopes such as users:read")
		return nil, nil
	}
	for _, scope := range scopes {
		if !slices.Contains(held, scope) {
			problems.Check("scopes", "you do not have the permissions behind "+scope)
			break
		}
	}
	return scopes, nil
}

func listCredentials(ctx context.Context, kind string, owner *string) ([]Credential, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return credentials.Table.Select(ctx, db, "WHERE kind = ? AND (? IS NULL OR created_by = ?) ORDER BY revoked_at IS NOT NULL, created_at DESC, id DESC", kind, owner, owner)
}

func listTokens(ctx context.Context, owner string) ([]Credential, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	switch strings.TrimSpace(owner) {
	case "", "mine":
		return listCredentials(ctx, personalToken, &scope.UserID)
	case "all":
		if err := scope.Require(access.UsersManage); err != nil {
			return nil, err
		}
		return listCredentials(ctx, personalToken, nil)
	}
	return nil, fault.Field("invalid query", "owner", "must be mine or all")
}

func createToken(ctx context.Context, request CreateTokenRequest) (*createdToken, error) {
	token, secret, err := draftCredential(ctx, personalToken, request)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	usable, err := database.First(ctx, db, database.Value[int],
		"SELECT COUNT(*) FROM api_tokens WHERE kind = 'personal' AND created_by = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)", token.CreatedBy, clock.Now())
	if err != nil {
		return nil, err
	}
	if *usable >= mostTokens {
		return nil, fault.Newf(fault.Validation, "too_many_api_tokens", "a user can have at most %d active API tokens", mostTokens)
	}
	return &createdToken{*token, secret}, issueCredential(ctx, token)
}

func draftCredential(ctx context.Context, kind string, request CreateTokenRequest) (*Credential, string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, "", err
	}
	var problems fault.Problems
	name := strings.TrimSpace(request.Name)
	if name == "" || utf8.RuneCountInString(name) > longestTokenName {
		problems.Check("name", "must have between 1 and 100 characters")
	}
	scopes, err := tidyScopes(ctx, request.Scopes, &problems)
	if err != nil {
		return nil, "", err
	}
	now := clock.Now()
	if request.Expires != nil && !request.Expires.After(now) {
		problems.Check("expires_at", "must be in the future")
	}
	if err := problems.Failure("invalid API token"); err != nil {
		return nil, "", err
	}
	identifier, _ := auth.IssueToken()
	token := &Credential{
		ID: clock.NewID(), Kind: kind, Name: name, Scopes: scopes, CreatedBy: scope.UserID,
		Prefix: tokenPrefix + identifier[:tokenIDLength], CreatedAt: clock.Moment{Time: now},
	}
	if request.Expires != nil {
		token.Expires = &clock.Moment{Time: request.Expires.UTC()}
	}
	return token, token.renew(), nil
}

func (c *Credential) renew() (secret string) {
	random, _ := auth.IssueToken()
	secret = c.Prefix + "_" + random
	c.Digest = auth.TokenDigest(secret)
	return secret
}

func issueCredential(ctx context.Context, token *Credential) error {
	changes := []change.Field{
		{Field: "name", New: token.Name},
		{Field: "prefix", New: token.Prefix},
		{Field: "scopes", New: token.Scopes},
		{Field: "expires_at", New: audited(token.Expires)},
	}
	if err := credentials.Act(ctx, createdVerb, token, changes, credentials.Table.Insert); err != nil {
		return err
	}
	return noteCredential(ctx, tokenCreated, token)
}

func audited(moment *clock.Moment) any {
	if moment == nil {
		return nil
	}
	return clock.Offset(moment.Time)
}

func noteCredential(ctx context.Context, kind string, token *Credential) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	RecordSecurity(ctx, SecurityEvent{UserID: &token.CreatedBy, Kind: kind, Client: Client{IP: change.From(ctx).IP}, Metadata: map[string]any{
		"token_id": token.ID, "token_name": token.Name, "token_prefix": token.Prefix, "actor_user_id": scope.UserID,
	}})
	return nil
}

func findCredential(ctx context.Context, written string) (*Credential, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, credentialNotFound()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	token, err := credentials.Table.Find(ctx, db, id)
	if err == nil && token == nil {
		err = credentialNotFound()
	}
	return token, err
}

func revokeCredential(ctx context.Context, id string) (*Credential, error) {
	token, err := findCredential(ctx, id)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	manager := access.UsersManage
	if token.Kind == deviceToken {
		manager = access.SettingsManage
	}
	if token.CreatedBy != scope.UserID && !scope.Has(manager) {
		return nil, credentialNotFound()
	}
	if token.Revoked != nil {
		return token, nil
	}
	token.Revoked = &clock.Moment{Time: clock.Now()}
	changes := []change.Field{{Field: "revoked_at", New: audited(token.Revoked)}}
	if err := credentials.Act(ctx, revokedVerb, token, changes, credentials.Table.Update); err != nil {
		return nil, err
	}
	return token, noteCredential(ctx, tokenRevoked, token)
}

func credentialNotFound() error {
	return fault.New(fault.NotFound, "api_token_not_found", "API token was not found")
}

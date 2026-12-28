package authority

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/fault"
	"aphel/module"
)

const CodeInactive = "plugin_authority_inactive"

type Authority struct {
	UserID      string            `json:"user_id"`
	Plugin      *string           `json:"plugin"`
	Automation  *string           `json:"automation"`
	Execution   *change.Execution `json:"execution"`
	TokenID     *string           `json:"token_id"`
	Permissions [][2]string       `json:"permissions"`
	Teams       []string          `json:"teams"`
}

type PluginPolicy interface {
	Reauthorize(ctx context.Context, plugin string, scope *access.Scope) (*access.Scope, error)
}

func Capture(ctx context.Context) (*Authority, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return Of(ctx, scope)
}

func Of(ctx context.Context, scope *access.Scope) (*Authority, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	captured := &Authority{UserID: scope.UserID, Execution: change.From(ctx).Execution, Permissions: [][2]string{}, Teams: append([]string{}, scope.TeamIDs...)}
	captured.Plugin, captured.Automation = optional(scope.Plugin()), optional(scope.Automation())
	if scope.Token != nil {
		captured.TokenID = &scope.Token.ID
	}
	for _, grant := range scope.Grants(app.Catalog()) {
		captured.Permissions = append(captured.Permissions, [2]string{string(grant.Permission), grant.Reach.String()})
	}
	slices.SortFunc(captured.Permissions, func(left, right [2]string) int { return slices.Compare(left[:], right[:]) })
	captured.Permissions = slices.Compact(captured.Permissions)
	return captured, nil
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func inactive(message string) error { return fault.New(fault.Forbidden, CodeInactive, message) }

func (a *Authority) Resolve(ctx context.Context) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	current, err := app.LoadScope(ctx, a.UserID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, inactive("the original authority is no longer active")
	}
	scope := a.ceiling(current)
	if a.Automation != nil {
		scope = scope.ActingAs(access.AutomationService, *a.Automation)
	}
	if a.Plugin != nil {
		policy, err := module.Require[PluginPolicy](ctx, module.CodeContractUnavailable, "no provider reauthorizes plugins")
		if err != nil {
			return nil, err
		}
		if scope, err = policy.Reauthorize(ctx, *a.Plugin, scope); err != nil {
			return nil, err
		}
	}
	if a.TokenID == nil {
		return scope, nil
	}
	allowed, err := tokenScopes(ctx, *a.TokenID, a.UserID)
	if err != nil {
		return nil, err
	}
	if allowed == nil {
		return nil, inactive("the original API token is revoked or expired")
	}
	return throughToken(app, scope, *a.TokenID, allowed), nil
}

func throughToken(app *module.App, scope *access.Scope, token string, allowed []string) *access.Scope {
	return scope.ThroughToken(access.Token{ID: token, Allows: func(permission access.Permission) bool {
		return slices.Contains(allowed, permission.TokenScope())
	}}, app.Catalog())
}

func Requester(ctx context.Context, userID string, tokenID *string) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := app.LoadScope(ctx, userID)
	if err != nil || scope == nil || tokenID == nil {
		return scope, err
	}
	allowed, err := tokenScopes(ctx, *tokenID, userID)
	if err != nil || allowed == nil {
		return nil, err
	}
	return throughToken(app, scope, *tokenID, allowed), nil
}

func (a *Authority) ceiling(current *access.Scope) *access.Scope {
	var grants []access.Grant
	for _, saved := range a.Permissions {
		permission := access.Permission(saved[0])
		most, known := access.ParseReach(saved[1])
		held, granted := current.ReachOf(permission)
		if known && granted {
			grants = append(grants, access.Grant{Permission: permission, Reach: min(held, most)})
		}
	}
	scope := access.NewScope(a.UserID, current.RoleKey, grants)
	scope.Modules = current.Modules
	for _, team := range current.TeamIDs {
		if slices.Contains(a.Teams, team) {
			scope.TeamIDs = append(scope.TeamIDs, team)
		}
	}
	return scope
}

func (a *Authority) Context(ctx context.Context) (context.Context, error) {
	scope, err := a.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	ctx = access.With(ctx, scope)
	if a.Execution != nil {
		ctx = a.Execution.Within(ctx)
	}
	return ctx, nil
}

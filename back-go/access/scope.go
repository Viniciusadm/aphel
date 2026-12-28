package access

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"aphel/fault"
)

const (
	AdminRole  = "admin"
	SystemRole = "system"
	SystemUser = "system"

	CodePermissionDenied  = "permission_denied"
	CodeInsufficientScope = "insufficient_scope"
)

type Service struct {
	Kind string
	ID   string
}

type Token struct {
	ID     string
	Allows func(Permission) bool
}

type Scope struct {
	UserID    string
	RoleKey   string
	TeamIDs   []string
	Modules   []string
	Extension []Definition
	Service   *Service
	Token     *Token

	grants     map[Permission]Reach
	everything bool
	origin     *Scope
}

func NewScope(userID, roleKey string, grants []Grant) *Scope {
	built := &Scope{UserID: userID, RoleKey: roleKey, grants: make(map[Permission]Reach, len(grants))}
	for _, grant := range grants {
		built.grants[grant.Permission] = max(built.grants[grant.Permission], grant.Reach)
	}
	return built
}

func NewFullScope(userID, roleKey string) *Scope {
	return &Scope{UserID: userID, RoleKey: roleKey, everything: true}
}

func System() *Scope { return NewFullScope(SystemUser, SystemRole) }

func (s *Scope) IsSystem() bool { return s.UserID == SystemUser }

func (s *Scope) Everything() bool { return s.everything }

func (s *Scope) ReachOf(permission Permission) (Reach, bool) {
	if s.everything {
		return Organization, true
	}
	reach, ok := s.grants[permission]
	return reach, ok
}

func (s *Scope) Has(permission Permission) bool {
	_, ok := s.ReachOf(permission)
	return ok
}

func (s *Scope) Require(permission Permission) error {
	if s.Has(permission) {
		return nil
	}
	if s.Token != nil && !s.Token.Allows(permission) {
		return fault.Newf(fault.Forbidden, CodeInsufficientScope, "the API token does not have the scope for %s", permission)
	}
	return fault.Newf(fault.Forbidden, CodePermissionDenied, "missing permission %s", permission)
}

func (s *Scope) Grants(catalog []Definition) []Grant {
	var grants []Grant
	if s.everything {
		for _, definition := range slices.Concat(catalog, s.Extension) {
			grants = append(grants, Grant{definition.Permission, Organization})
		}
		return grants
	}
	for permission, reach := range maps.All(s.grants) {
		grants = append(grants, Grant{permission, reach})
	}
	slices.SortFunc(grants, func(left, right Grant) int { return cmp.Compare(left.Permission, right.Permission) })
	return grants
}

func (s *Scope) ThroughToken(token Token, catalog []Definition) *Scope {
	narrowed := s.Narrowed(catalog, token.Allows)
	narrowed.Token = &token
	return narrowed
}

type Shares int

const (
	NotShared Shares = iota
	SharedToRead
	SharedToEdit
)

type Visibility struct {
	Reach   Reach
	UserID  string
	TeamIDs []string
	Shares  Shares
}

func (s *Scope) RequireOrganization(permission Permission) error {
	if err := s.Require(permission); err != nil {
		return err
	}
	if reach, _ := s.ReachOf(permission); reach != Organization {
		return fault.New(fault.Forbidden, CodePermissionDenied, "you are not allowed to change this record")
	}
	return nil
}

func (s *Scope) Visible(permission Permission) (Visibility, error) {
	if err := s.Require(permission); err != nil {
		return Visibility{}, err
	}
	reach, _ := s.ReachOf(permission)
	if reach == Organization {
		return Visibility{Reach: reach}, nil
	}
	visible := Visibility{Reach: reach, UserID: s.UserID, Shares: permission.shares()}
	if reach == Team {
		visible.TeamIDs = s.TeamIDs
	}
	return visible, nil
}

type contextKey struct{}

func With(ctx context.Context, scope *Scope) context.Context {
	return context.WithValue(ctx, contextKey{}, scope)
}

func From(ctx context.Context) (*Scope, error) {
	scope, ok := ctx.Value(contextKey{}).(*Scope)
	if !ok {
		return nil, fault.New(fault.Unauthorized, "", "missing session")
	}
	return scope, nil
}

func Require(ctx context.Context, permission Permission) error {
	scope, err := From(ctx)
	if err != nil {
		return err
	}
	return scope.Require(permission)
}

func RequireAny(ctx context.Context, permissions ...Permission) error {
	scope, err := From(ctx)
	if err != nil {
		return err
	}
	names := make([]string, len(permissions))
	for index, permission := range permissions {
		if scope.Require(permission) == nil {
			return nil
		}
		names[index] = string(permission)
	}
	return fault.New(fault.Forbidden, CodePermissionDenied, "missing one of the permissions "+strings.Join(names, ", "))
}

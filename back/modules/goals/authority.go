package goals

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/contracts/crm"
	"aphel/fault"
)

type authority struct {
	all       bool
	users     []string
	teams     []string
	actor     string
	seenTeams []string
}

func authorityOf(ctx context.Context) (*authority, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found := &authority{actor: scope.UserID, seenTeams: scope.TeamIDs}
	reach, manages := scope.ReachOf(crm.ManageGoals)
	switch {
	case !manages:
	case reach == access.Organization:
		found.all = true
	case reach == access.Team:
		members, err := teamMembers(ctx, scope.TeamIDs)
		if err != nil {
			return nil, err
		}
		found.users, found.teams = append(members, scope.UserID), scope.TeamIDs
	default:
		found.users = []string{scope.UserID}
	}
	return found, nil
}

func managing(ctx context.Context) (*authority, error) {
	if err := access.Require(ctx, crm.ManageGoals); err != nil {
		return nil, err
	}
	return authorityOf(ctx)
}

func (a *authority) seenUsers() []string {
	if len(a.users) == 0 {
		return []string{a.actor}
	}
	return a.users
}

func (a *authority) sees(row *goal) bool {
	switch {
	case a.all || row.OwnerType == ofOrganization:
		return true
	case row.OwnerType == ofUser:
		return slices.Contains(a.seenUsers(), *row.UserID)
	}
	return slices.Contains(a.seenTeams, *row.TeamID)
}

func (a *authority) allows(row *goal) bool {
	switch {
	case a.all:
		return true
	case row.OwnerType == ofUser:
		return slices.Contains(a.users, *row.UserID)
	case row.OwnerType == ofTeam:
		return slices.Contains(a.teams, *row.TeamID)
	}
	return false
}

func (a *authority) check(row *goal) error {
	if a.allows(row) {
		return nil
	}
	return fault.New(fault.Forbidden, access.CodePermissionDenied, "goals.manage does not cover this goal owner")
}

func (a *authority) checkOwner(ctx context.Context, row *goal) error {
	if err := a.check(row); err != nil {
		return err
	}
	found, field, err := []Option(nil), "user_id", error(nil)
	switch row.OwnerType {
	case ofOrganization:
		return nil
	case ofTeam:
		field = "team_id"
		found, err = teams(ctx, []string{*row.TeamID}, false)
	default:
		found, err = users(ctx, []string{*row.UserID}, false)
	}
	if err != nil || len(found) > 0 {
		return err
	}
	return fault.Field(invalid, field, "is not an active member or team of the organization")
}

type Owners struct {
	CanManage    bool     `json:"can_manage"`
	Organization bool     `json:"organization"`
	Users        []Option `json:"users"`
	Teams        []Option `json:"teams"`
}

func ownerOptions(ctx context.Context) (*Owners, error) {
	allowed, err := authorityOf(ctx)
	if err != nil {
		return nil, err
	}
	found := &Owners{Organization: allowed.all}
	if found.Users, err = users(ctx, allowed.users, allowed.all); err != nil {
		return nil, err
	}
	if found.Teams, err = teams(ctx, allowed.teams, allowed.all); err != nil {
		return nil, err
	}
	found.CanManage = found.Organization || len(found.Users) > 0
	return found, nil
}

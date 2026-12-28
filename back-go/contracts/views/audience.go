package views

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/payload"
)

const WidestSettings = 16 * 1024

type Audience struct {
	Visibility Visibility
	OwnerID    *string
	TeamID     *string
}

func (a Audience) ownedBy(scope *access.Scope) bool {
	return a.OwnerID != nil && *a.OwnerID == scope.UserID
}

func (a Audience) reaches(scope *access.Scope) bool {
	return a.TeamID != nil && slices.Contains(scope.TeamIDs, *a.TeamID)
}

func (a Audience) VisibleTo(scope *access.Scope) bool {
	return a.Visibility == Organization || a.ownedBy(scope) || a.Visibility == Team && a.reaches(scope)
}

func (a Audience) EditableBy(scope *access.Scope) bool {
	return scope.Has(access.SettingsManage) || a.ownedBy(scope) && a.Visibility != Organization
}

func (a Audience) SharableBy(scope *access.Scope) bool {
	switch a.Visibility {
	case Organization:
		return scope.Has(access.SettingsManage)
	case Team:
		return a.TeamID != nil && (scope.Has(access.SettingsManage) || a.reaches(scope))
	}
	return true
}

func (a Audience) CheckTeam(ctx context.Context, noun string, problems *fault.Problems) error {
	switch {
	case a.Visibility != Team:
		if a.TeamID != nil {
			problems.Check("team_id", "is only accepted by team "+noun+"s")
		}
	case a.TeamID == nil:
		problems.Check("team_id", "is required for team "+noun+"s")
	default:
		known, err := teamExists(ctx, *a.TeamID)
		if err != nil {
			return err
		}
		if !known {
			problems.Check("team_id", "team was not found")
		}
	}
	return nil
}

func ReadVisibility(written string, problems *fault.Problems) Visibility {
	known := Visibility(strings.TrimSpace(written))
	if !slices.Contains(known.Choices(), string(known)) {
		problems.Check("visibility", "must be private, team or organization")
	}
	return known
}

func ReadTeam(written *string, problems *fault.Problems) *string {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil
	}
	id, valid := clock.ParseID(*written)
	if !valid {
		problems.Check("team_id", "must be a valid id")
		return nil
	}
	return &id
}

func ReadSettings(written any, problems *fault.Problems) (map[string]any, error) {
	if written == nil {
		return map[string]any{}, nil
	}
	chosen, valid := written.(map[string]any)
	if !valid {
		problems.Check("settings", "must be an object")
		return nil, nil
	}
	content, err := payload.Encode(chosen)
	if len(content) > WidestSettings {
		problems.Check("settings", fmt.Sprintf("must have at most %d bytes", WidestSettings))
	}
	return chosen, err
}

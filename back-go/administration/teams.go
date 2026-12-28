package administration

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/tenant"
)

type TeamMemberRequest struct {
	UserID  string `json:"user_id"`
	Manager bool   `json:"is_manager,default"`
}

type TeamRequest struct {
	Name     string              `json:"name"`
	ParentID *string             `json:"parent_team_id"`
	Members  []TeamMemberRequest `json:"members,default"`
}

type UpdateTeamRequest struct {
	Name     *string                  `json:"name"`
	ParentID payload.Optional[string] `json:"parent_team_id"`
	Members  *[]TeamMemberRequest     `json:"members"`
}

func listTeams(ctx context.Context, page httpapi.Page) ([]Team, int, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, 0, err
	}
	found, total, err := list(ctx, teams.Table, page, "name, id")
	if err != nil {
		return nil, 0, err
	}
	return found, total, fillMembers(ctx, found)
}

func findTeam(ctx context.Context, id string) (*Team, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := teams.Table.Select(ctx, db, "WHERE id = ?", id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fault.New(fault.NotFound, "team_not_found", "team was not found")
	}
	found[0].formerName = found[0].Name
	return &found[0], fillMembers(ctx, found)
}

func createTeam(ctx context.Context, request TeamRequest) (*Team, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	created := &Team{ID: clock.NewID(), ParentID: request.ParentID}
	if err := draftTeam(ctx, created, request.Name, request.Members); err != nil {
		return nil, err
	}
	if err := teams.Create(ctx, created); err != nil {
		return nil, err
	}
	return findTeam(ctx, created.ID)
}

func updateTeam(ctx context.Context, id string, expected *time.Time, request UpdateTeamRequest) (*Team, error) {
	current, err := findTeam(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := teams.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	updated, name := *current, current.Name
	if request.Name != nil {
		name = *request.Name
	}
	if request.ParentID.Set {
		updated.ParentID = request.ParentID.Value
	}
	members := make([]TeamMemberRequest, len(current.Members))
	for index, member := range current.Members {
		members[index] = TeamMemberRequest{member.UserID, member.Manager}
	}
	if request.Members != nil {
		members = *request.Members
	}
	if err := draftTeam(ctx, &updated, name, members); err != nil {
		return nil, err
	}
	if err := teams.Update(ctx, current, &updated); err != nil {
		return nil, err
	}
	return findTeam(ctx, id)
}

func deleteTeam(ctx context.Context, id string) error {
	team, err := findTeam(ctx, id)
	if err != nil {
		return err
	}
	return teams.Delete(ctx, team)
}

func draftTeam(ctx context.Context, team *Team, name string, members []TeamMemberRequest) error {
	var problems fault.Problems
	team.Name = tidyName(name, &problems)
	parents, err := tidyParent(ctx, team, &problems)
	if err != nil {
		return err
	}
	if team.Members, err = tidyMembers(ctx, members, &problems); err != nil {
		return err
	}
	if err := problems.Failure("invalid team"); err != nil {
		return err
	}
	if team.ParentID == nil {
		return nil
	}
	seen := map[string]bool{}
	for above := *team.ParentID; above != "" && !seen[above]; above = parents[above] {
		if above == team.ID {
			return fault.New(fault.Validation, "team_cycle", "a team cannot be placed under itself or one of its sub-teams")
		}
		seen[above] = true
	}
	return nil
}

func tidyParent(ctx context.Context, team *Team, problems *fault.Problems) (map[string]string, error) {
	if team.ParentID == nil {
		return nil, nil
	}
	parent := strings.TrimSpace(*team.ParentID)
	team.ParentID = nil
	if parent == "" {
		return nil, nil
	}
	parents, err := parentsOfTeams(ctx)
	if err != nil {
		return nil, err
	}
	if _, known := parents[parent]; !known {
		problems.Check("parent_team_id", "team was not found")
		return parents, nil
	}
	team.ParentID = &parent
	return parents, nil
}

func tidyMembers(ctx context.Context, written []TeamMemberRequest, problems *fault.Problems) ([]TeamMember, error) {
	field := func(index int) string { return fmt.Sprintf("members[%d].user_id", index) }
	places := map[string]int{}
	var members []TeamMember
	var ids []string
	for index, member := range written {
		id := strings.TrimSpace(member.UserID)
		if id == "" {
			problems.Check(field(index), "is required")
			continue
		}
		if _, repeated := places[id]; repeated {
			problems.Check(field(index), "is duplicated")
			continue
		}
		places[id] = index
		ids = append(ids, id)
		members = append(members, TeamMember{UserID: id, Manager: member.Manager})
	}
	known, err := joinedUsers(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if !known[id] {
			problems.Check(field(places[id]), "is not a member of the organization")
		}
	}
	return members, nil
}

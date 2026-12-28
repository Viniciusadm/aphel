package administration

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/identity"
	"aphel/mail"
)

const (
	longestMemberName = 140
	invalidAddress    = "must be a valid email address"
	unknownRole       = "role was not found"
)

type InviteMemberRequest struct {
	Email  string `json:"email"`
	RoleID string `json:"role_id"`
}

type ChangeMemberRoleRequest struct {
	RoleID string `json:"role_id"`
}

type ChangeMemberEmailRequest struct {
	Email          string `json:"email"`
	NotifyPrevious *bool  `json:"notify_previous"`
	MarkVerified   bool   `json:"mark_verified,default"`
}

type ChangeMemberTeamsRequest struct {
	TeamIDs []string `json:"team_ids"`
}

type ChangeMemberAdditionalRolesRequest struct {
	RoleIDs []string `json:"role_ids"`
}

type invitedMember struct {
	*Member
	Link *string `json:"invitation_link"`
}

type readdressedMember struct {
	*Member
	Link *string `json:"link"`
}

type resetAnswer struct {
	Emailed bool    `json:"emailed"`
	Link    *string `json:"link"`
}

func alreadyMember() error {
	return fault.New(fault.Conflict, "already_member", "this user already belongs to the organization")
}

func emailTaken() error {
	return fault.New(fault.Conflict, "email_taken", "another user already has this email")
}

func notInvited() error {
	return fault.New(fault.Conflict, "not_invited", "this member has no pending invitation")
}

func invalidStatus(message string) error {
	return fault.New(fault.Conflict, "invalid_member_status", message)
}

func (m *Member) address() any { return map[string]any{"email": m.Email} }

func inviteMember(ctx context.Context, request InviteMemberRequest) (*invitedMember, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.UsersManage); err != nil {
		return nil, err
	}
	var problems fault.Problems
	email, valid := identity.ParseEmail(request.Email)
	if !valid {
		problems.Check("email", invalidAddress)
	}
	role, err := findRoleSummary(ctx, request.RoleID)
	if err != nil {
		return nil, err
	}
	if role == nil {
		problems.Check("role_id", unknownRole)
	}
	if err := problems.Failure("invalid invitation"); err != nil {
		return nil, err
	}
	local, _, _ := strings.Cut(email, "@")
	name := []rune(local)
	member := &Member{ID: clock.NewID(), Email: email, Name: string(name[:min(len(name), longestMemberName)]), Role: *role}
	var link string
	err = member.act(ctx, "invited", map[string]any{"role_id": role.ID, "email": email}, nil, func(ctx context.Context, tx *database.Tx) (err error) {
		if err := member.insert(ctx, tx, scope.UserID); err != nil {
			return err
		}
		link, err = identity.IssueInvitation(ctx, tx, member.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	delivery, err := identity.SendInvitation(ctx, scope.UserID, email, link)
	if err != nil {
		return nil, err
	}
	created, err := findMember(ctx, member.ID)
	return &invitedMember{created, delivery.Link}, err
}

func resendInvitation(ctx context.Context, id string) (*invitedMember, error) {
	member, err := findMember(ctx, id)
	if err != nil {
		return nil, err
	}
	if member.Status != invited {
		return nil, notInvited()
	}
	var link string
	err = member.act(ctx, "invitation_resent", member.address(), nil, func(ctx context.Context, tx *database.Tx) (err error) {
		if err := member.lockInvited(ctx, tx); err != nil {
			return err
		}
		link, err = identity.ReplaceInvitation(ctx, tx, member.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	delivery, err := deliverInvitation(ctx, member.Email, link)
	return &invitedMember{member, delivery.Link}, err
}

func deliverInvitation(ctx context.Context, email, link string) (mail.Delivery, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return mail.Delivery{}, err
	}
	return identity.SendInvitation(ctx, scope.UserID, email, link)
}

func cancelInvitation(ctx context.Context, id string) error {
	member, err := findMember(ctx, id)
	if err != nil {
		return err
	}
	if member.Status != invited {
		return notInvited()
	}
	return member.act(ctx, "invitation_cancelled", member.address(), nil, member.cancel)
}

func versioned(ctx context.Context, id string, expected *time.Time) (*Member, error) {
	member, err := findMember(ctx, id)
	if err != nil {
		return nil, err
	}
	return member, crud.CheckVersion(expected, member.UpdatedAt.Time)
}

func (m *Member) alter(ctx context.Context, agent *string, verb, field string, payload map[string]any, old, new any, write step) (*Member, error) {
	payload["user_id"] = m.ID
	if err := m.act(ctx, verb, payload, []change.Field{{Field: field, Old: old, New: new}}, write); err != nil {
		return nil, err
	}
	key := "role"
	if verb != "role_changed" {
		key = strings.TrimPrefix(field, "additional_")
	}
	return m.reported(ctx, agent, identity.SecurityEvent{Kind: identity.PermissionChanged, Metadata: map[string]any{
		"change": "member_" + field, "old_" + key: old, "new_" + key: new,
	}})
}

func (m *Member) reported(ctx context.Context, agent *string, event identity.SecurityEvent) (*Member, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	event.UserID, event.Client = &m.ID, identity.Client{IP: change.From(ctx).IP, Agent: agent}
	event.Metadata["actor_user_id"] = scope.UserID
	identity.RecordSecurity(ctx, event)
	return findMember(ctx, m.ID)
}

func changeRole(ctx context.Context, id string, expected *time.Time, agent *string, request ChangeMemberRoleRequest) (*Member, error) {
	member, err := versioned(ctx, id, expected)
	if err != nil {
		return nil, err
	}
	role, err := findRoleSummary(ctx, request.RoleID)
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, fault.Field("invalid role", "role_id", unknownRole)
	}
	if role.ID == member.Role.ID {
		return member, nil
	}
	payload := map[string]any{"old_role_id": member.Role.ID, "new_role_id": role.ID}
	return member.alter(ctx, agent, "role_changed", "role", payload, member.Role.Name, role.Name,
		func(ctx context.Context, tx *database.Tx) error { return member.saveRole(ctx, tx, *role) })
}

func changeAdditionalRoles(ctx context.Context, id string, expected *time.Time, agent *string, request ChangeMemberAdditionalRolesRequest) (*Member, error) {
	member, err := versioned(ctx, id, expected)
	if err != nil {
		return nil, err
	}
	roles, problems, err := chosen(ctx, "roles", "id, `key`, name, is_system", "role_ids", unknownRole, request.RoleIDs, scanRole, func(role RoleSummary) string {
		if role.admin() {
			return "the administrator role can only be the main role"
		}
		return ""
	})
	if err != nil {
		return nil, err
	}
	if err := problems.Failure("invalid roles"); err != nil {
		return nil, err
	}
	roles = slices.DeleteFunc(roles, func(role RoleSummary) bool { return role.ID == member.Role.ID })
	oldIDs, oldNames := labels(member.Additional)
	newIDs, newNames := labels(roles)
	if slices.Equal(oldNames, newNames) {
		return member, nil
	}
	return member.alter(ctx, agent, "additional_roles_changed", "additional_roles", map[string]any{"old_role_ids": oldIDs, "new_role_ids": newIDs}, oldNames, newNames,
		func(ctx context.Context, tx *database.Tx) error { return member.saveAdditional(ctx, tx, newIDs) })
}

func changeTeams(ctx context.Context, id string, expected *time.Time, agent *string, request ChangeMemberTeamsRequest) (*Member, error) {
	member, err := versioned(ctx, id, expected)
	if err != nil {
		return nil, err
	}
	teams, problems, err := chosen(ctx, "teams", "id, name", "team_ids", "team was not found", request.TeamIDs, scanNamed, func(Named) string { return "" })
	if err != nil {
		return nil, err
	}
	if err := problems.Failure("invalid teams"); err != nil {
		return nil, err
	}
	oldIDs, oldNames := labels(byName(member.Teams))
	newIDs, newNames := labels(teams)
	if slices.Equal(oldIDs, newIDs) {
		return member, nil
	}
	return member.alter(ctx, agent, "teams_changed", "teams", map[string]any{"old_team_ids": oldIDs, "new_team_ids": newIDs}, oldNames, newNames,
		func(ctx context.Context, tx *database.Tx) error { return member.saveTeams(ctx, tx, newIDs) })
}

func setStatus(ctx context.Context, id, from, refusal, verb string, write func(*Member) step) (*Member, error) {
	member, err := findMember(ctx, id)
	if err != nil {
		return nil, err
	}
	if member.Status != from {
		return nil, invalidStatus(refusal)
	}
	if err := member.act(ctx, verb, member.address(), nil, write(member)); err != nil {
		return nil, err
	}
	return findMember(ctx, id)
}

func suspendMember(ctx context.Context, id string) (*Member, error) {
	return setStatus(ctx, id, active, "only active members can be suspended", "suspended", func(m *Member) step { return m.suspend })
}

func reactivateMember(ctx context.Context, id string) (*Member, error) {
	return setStatus(ctx, id, deactivated, "only deactivated members can be reactivated", "reactivated", func(m *Member) step { return m.reactivate })
}

func removeMember(ctx context.Context, id string) error {
	member, err := findMember(ctx, id)
	if err != nil {
		return err
	}
	return member.act(ctx, "removed", member.address(), nil, member.remove)
}

func resetMemberPassword(ctx context.Context, id string) (*resetAnswer, error) {
	member, err := findMember(ctx, id)
	if err != nil {
		return nil, err
	}
	delivery, err := identity.SendPasswordReset(ctx, member.ID)
	if err != nil {
		return nil, err
	}
	return &resetAnswer{delivery.Sent, delivery.Link}, delivery.Failure()
}

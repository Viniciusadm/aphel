package administration

import (
	"slices"
	"testing"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
)

func (s *stage) member(id string) *Member {
	s.Helper()
	found, err := findMember(s.ctx, id)
	s.must(err)
	return found
}

func (s *stage) onlyAdmin(name string) string {
	s.Helper()
	s.run("UPDATE users SET role_id = 'member' WHERE role_id = 'admin'")
	return s.user(name, active, "admin")
}

func TestMembers(t *testing.T) {
	s := open(t)
	for name, check := range map[string]func(*stage){
		"the last administrator stays":                     lastAdministratorStays,
		"administrators cannot suspend each other at once": administratorsSuspendingEachOther,
		"the main role is never also an additional one":    mainRoleIsNotAdditional,
		"additional roles are checked":                     additionalRolesAreChecked,
		"teams change with the member":                     teamsChangeWithTheMember,
		"suspending ends the sessions":                     suspendingEndsTheSessions,
		"removing keeps who had joined":                    removingKeepsWhoJoined,
		"invitations are sent once and can be cancelled":   invitationsAreCancelled,
		"emails of administrators belong to them":          emailsOfAdministrators,
	} {
		t.Run(name, func(t *testing.T) { check(s.in(t)) })
	}
}

func lastAdministratorStays(s *stage) {
	last := s.onlyAdmin("last")
	s.user("former", deactivated, "admin")
	_, err := changeRole(s.ctx, last, nil, nil, ChangeMemberRoleRequest{"member"})
	s.refused("changing the role", err, "last_admin")
	_, err = suspendMember(s.ctx, last)
	s.refused("suspending", err, "last_admin")
	s.refused("removing", removeMember(s.ctx, last), "last_admin")
	if known := s.member(last); known.Status != active || known.Role.ID != "admin" || len(s.events(last)) != 0 {
		s.Errorf("the refusals left %+v and %v", known, s.events(last))
	}
	s.user("second", active, "admin")
	if changed, err := changeRole(s.ctx, last, nil, nil, ChangeMemberRoleRequest{"member"}); err != nil || changed.Role.ID != "member" {
		s.Errorf("with another administrator: %+v, %v", changed, err)
	}
}

func administratorsSuspendingEachOther(s *stage) {
	first := s.onlyAdmin("first")
	second := s.user("other", active, "admin")
	answers := make(chan error, 2)
	for _, id := range []string{first, second} {
		go func() {
			_, err := suspendMember(s.ctx, id)
			answers <- err
		}()
	}
	for range cap(answers) {
		if err := <-answers; err != nil && !fault.Is(err, "last_admin") && !fault.Is(err, fault.CodeConcurrent) {
			s.Errorf("got %v", err)
		}
	}
	if left := s.values("SELECT id FROM users WHERE role_id = 'admin' AND status = 'active'"); len(left) == 0 {
		s.Error("nobody administers the organization")
	}
}

func mainRoleIsNotAdditional(s *stage) {
	user := s.user("roles", active, "member")
	changed, err := changeAdditionalRoles(s.ctx, user, nil, nil, ChangeMemberAdditionalRolesRequest{[]string{"member", "manager", "manager"}})
	if err != nil || len(changed.Additional) != 1 || changed.Additional[0].ID != "manager" {
		s.Fatalf("additional roles %+v, %v", changed, err)
	}
	promoted, err := changeRole(s.ctx, user, &changed.UpdatedAt.Time, nil, ChangeMemberRoleRequest{"manager"})
	if err != nil || promoted.Role.ID != "manager" || len(promoted.Additional) != 0 {
		s.Errorf("promoted to %+v, %v", promoted, err)
	}
	_, err = changeRole(s.ctx, user, new(changed.UpdatedAt.Add(-time.Hour)), nil, ChangeMemberRoleRequest{"member"})
	s.refused("an old version", err, "version_conflict")
	before := len(s.events(user))
	if _, err := changeRole(s.ctx, user, nil, nil, ChangeMemberRoleRequest{"manager"}); err != nil || len(s.events(user)) != before {
		s.Errorf("the same role left %v, %v", s.events(user), err)
	}
}

func additionalRolesAreChecked(s *stage) {
	user := s.user("checked", active, "member")
	_, err := changeAdditionalRoles(s.ctx, user, nil, nil, ChangeMemberAdditionalRolesRequest{[]string{"manager", "admin", "unknown"}})
	if !slices.Equal(fieldsOf(err), []string{"role_ids[1]", "role_ids[2]"}) {
		s.Errorf("got %v", err)
	}
	if known := s.member(user); len(known.Additional) != 0 {
		s.Errorf("the refusal left %+v", known.Additional)
	}
}

func teamsChangeWithTheMember(s *stage) {
	user := s.user("walker", active, "member")
	left, err := createTeam(s.ctx, TeamRequest{Name: "Left", Members: []TeamMemberRequest{{UserID: user}}})
	s.must(err)
	kept, err := createTeam(s.ctx, TeamRequest{Name: "Kept", Members: []TeamMemberRequest{{UserID: user, Manager: true}}})
	s.must(err)
	joined, err := createTeam(s.ctx, TeamRequest{Name: "Joined"})
	s.must(err)
	changed, err := changeTeams(s.ctx, user, nil, nil, ChangeMemberTeamsRequest{[]string{kept.ID, joined.ID}})
	if err != nil || !slices.Equal(changed.Teams, []Named{{joined.ID, "Joined"}, {kept.ID, "Kept"}}) {
		s.Fatalf("teams %+v, %v", changed, err)
	}
	for _, team := range []*Team{left, kept, joined} {
		found, err := findTeam(s.ctx, team.ID)
		s.must(err)
		if touched := found.UpdatedAt.After(team.UpdatedAt.Time); touched != (team != kept) {
			s.Errorf("the version of %s changed: %t", team.Name, touched)
		}
		if team == kept && !found.Members[0].Manager {
			s.Error("the member no longer manages the team that did not change")
		}
	}
	if _, err := changeTeams(s.ctx, user, nil, nil, ChangeMemberTeamsRequest{[]string{"unknown"}}); !slices.Equal(fieldsOf(err), []string{"team_ids[0]"}) {
		s.Errorf("an unknown team: %v", err)
	}
	if emptied, err := changeTeams(s.ctx, user, nil, nil, ChangeMemberTeamsRequest{}); err != nil || len(emptied.Teams) != 0 {
		s.Errorf("leaving every team: %+v, %v", emptied, err)
	}
}

func suspendingEndsTheSessions(s *stage) {
	user := s.user("suspended", active, "member")
	s.run("INSERT INTO sessions (id, user_id, token_hash, expires_at) VALUES ('" + clock.NewID() + "', '" + user + "', 'hash', '2999-01-01')")
	if changed, err := suspendMember(s.ctx, user); err != nil || changed.Status != deactivated {
		s.Fatalf("%+v, %v", changed, err)
	}
	if open := s.values("SELECT id FROM sessions WHERE user_id = ? AND revoked_at IS NULL", user); len(open) != 0 {
		s.Error("the session is still open")
	}
	_, err := suspendMember(s.ctx, user)
	s.refused("suspending twice", err, "invalid_member_status")
	if changed, err := reactivateMember(s.ctx, user); err != nil || changed.Status != active {
		s.Errorf("reactivated %+v, %v", changed, err)
	}
	if found := s.events(user); !slices.Equal(found, []string{"member.suspended", "member.reactivated"}) {
		s.Errorf("the events are %v", found)
	}
}

func removingKeepsWhoJoined(s *stage) {
	joined, waiting := s.user("removed", active, "member"), s.user("waiting", invited, "member")
	_, err := createTeam(s.ctx, TeamRequest{Name: "Of the removed", Members: []TeamMemberRequest{{UserID: joined}}})
	s.must(err)
	s.must(removeMember(s.ctx, joined))
	if known := s.member(joined); known.Status != deactivated || len(known.Teams) != 0 {
		s.Errorf("who had joined became %+v", known)
	}
	s.must(removeMember(s.ctx, waiting))
	_, err = findMember(s.ctx, waiting)
	s.refused("who was only invited", err, CodeMemberNotFound)
}

func invitationsAreCancelled(s *stage) {
	request := InviteMemberRequest{" Guest@Library.test ", "member"}
	created, err := inviteMember(s.ctx, request)
	s.must(err)
	if created.Email != "guest@library.test" || created.Name != "guest" || created.Status != invited {
		s.Errorf("invited %+v", created.Member)
	}
	_, err = inviteMember(s.ctx, request)
	s.refused("inviting twice", err, "already_member")
	if _, err := inviteMember(s.ctx, InviteMemberRequest{"nothing", "unknown"}); !slices.Equal(fieldsOf(err), []string{"email", "role_id"}) {
		s.Errorf("an empty invitation: %v", err)
	}
	s.must(cancelInvitation(s.ctx, created.ID))
	_, err = findMember(s.ctx, created.ID)
	s.refused("a cancelled invitation", err, CodeMemberNotFound)
	joined := s.user("settled", active, "member")
	s.refused("cancelling who joined", cancelInvitation(s.ctx, joined), "not_invited")
	_, err = resendInvitation(s.ctx, joined)
	s.refused("inviting who joined again", err, "not_invited")
}

func emailsOfAdministrators(s *stage) {
	admin, user := s.user("chief", active, "admin"), s.user("clerk", active, "member")
	manager := s.as(access.ManagerRole, access.UsersManage)
	_, err := changeEmail(manager, admin, nil, nil, ChangeMemberEmailRequest{Email: "taken@library.test"})
	s.refused("a manager changing an administrator", err, "admin_member_protected")
	_, err = changeEmail(manager, user, nil, nil, ChangeMemberEmailRequest{Email: "CHIEF@library.test"})
	s.refused("an email in use", err, "email_taken")
	if _, err := changeEmail(manager, user, nil, nil, ChangeMemberEmailRequest{Email: "nothing"}); !slices.Equal(fieldsOf(err), []string{"email"}) {
		s.Errorf("an invalid email: %v", err)
	}
	if known := s.member(user); known.Email != "clerk@library.test" || len(s.events(user)) != 0 {
		s.Errorf("the refusals left %+v and %v", known, s.events(user))
	}
	if _, err := changeEmail(manager, user, nil, nil, ChangeMemberEmailRequest{Email: "new@library.test", MarkVerified: true}); err != nil {
		s.Fatal(err)
	}
	if verified := s.values("SELECT email FROM users WHERE id = ? AND email_verified_at IS NOT NULL", user); !slices.Equal(verified, []string{"new@library.test"}) {
		s.Errorf("verified %v", verified)
	}
}

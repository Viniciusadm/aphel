package access

import (
	"testing"

	"aphel/fault"
)

func TestPermission(t *testing.T) {
	for value, valid := range map[Permission]bool{"people.read": true, "a.b_1.c": true, "people": false, "people.": false, "People.read": false, "": false} {
		if value.Valid() != valid {
			t.Errorf("%q: valid should be %v", value, valid)
		}
	}
	for value, level := range map[Permission]Level{"a.read": View, "a.manage_x": Manage, "a.export": Manage, "a.update": Edit} {
		if value.Level() != level {
			t.Errorf("%q: got level %s", value, value.Level())
		}
	}
}

func TestScopeKeepsTheWidestReach(t *testing.T) {
	scope := NewScope("u", "member", []Grant{{"people.read", Own}, {"people.read", Team}, {"people.read", Own}})
	if visibility, err := scope.Visible("people.read"); err != nil || visibility.Reach != Team || visibility.Shares != SharedToRead {
		t.Errorf("got %+v, %v", visibility, err)
	}
	if err := scope.Require("people.update"); !fault.Is(err, CodePermissionDenied) {
		t.Errorf("got %v", err)
	}
}

func TestTokenNarrowsAnAdministrator(t *testing.T) {
	catalog := []Definition{{Permission: "people.read"}, {Permission: "people.update"}}
	token := Token{ID: "t", Allows: func(permission Permission) bool { return permission == "people.read" }}
	scope := NewFullScope("u", AdminRole).ThroughToken(token, catalog)
	if !scope.Has("people.read") || scope.Everything() {
		t.Error("the token should keep only what it allows")
	}
	if err := scope.Require("people.update"); !fault.Is(err, CodeInsufficientScope) {
		t.Errorf("got %v", err)
	}
}
func TestOwnReachLeavesTheTeamsOut(t *testing.T) {
	scope := NewScope("u", "member", []Grant{{"people.read", Own}, {"deals.read", Team}})
	scope.TeamIDs = []string{"t"}
	if visible, err := scope.Visible("people.read"); err != nil || visible.TeamIDs != nil {
		t.Errorf("own reach got the teams %v, %v", visible.TeamIDs, err)
	}
	if visible, err := scope.Visible("deals.read"); err != nil || len(visible.TeamIDs) != 1 {
		t.Errorf("team reach lost the teams: %v, %v", visible.TeamIDs, err)
	}
}

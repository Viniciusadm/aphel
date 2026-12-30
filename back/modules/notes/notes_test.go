package notes

import (
	"slices"
	"testing"

	"aphel/contracts/notes"
)

const (
	first  = "018f0000-0000-7000-8000-000000000001"
	second = "018f0000-0000-7000-8000-000000000002"
)

func written(visibility notes.Visibility, body string) *content {
	return &content{Body: body, Visibility: visibility}
}

func TestPreviewIsTheFirstLineWithoutMarkers(t *testing.T) {
	for body, wanted := range map[string]string{
		"\n  # **Reunião** `x`\nresto":   "Reunião x",
		"> - @[Ana](user:" + first + ")": "@Ana",
		"---\n":                          "---",
		" \n ":                           "",
	} {
		if found := preview(body); found != wanted {
			t.Errorf("%q: %q", body, found)
		}
	}
}

func TestOnlyNewMentionsOfTeamNotesAreAnnounced(t *testing.T) {
	one, both := "@[A](user:"+first+")", "@[A](user:"+first+") @[B](user:"+second+")"
	cases := []struct {
		next, previous *content
		wanted         []string
	}{
		{written(notes.Team, one), nil, []string{first}},
		{written(notes.Private, one), nil, nil},
		{written(notes.Team, both), written(notes.Team, one), []string{second}},
		{written(notes.Team, both), written(notes.Private, one), []string{first, second}},
	}
	for index, known := range cases {
		if found := announced(known.next, known.previous); !slices.Equal(found, known.wanted) {
			t.Errorf("%d: %v", index, found)
		}
	}
}

func TestBodiesOfPrivateNotesAreRedactedInTheAudit(t *testing.T) {
	changes, err := differences(written(notes.Private, "a"), written(notes.Team, "b"))
	if err != nil || len(changes) != 2 {
		t.Fatalf("%+v %v", changes, err)
	}
	for _, changed := range changes {
		if changed.Field == "body" && (changed.Old == "a" || changed.New == "b") {
			t.Errorf("%+v", changed)
		}
	}
}

func TestReadersOnlyManageTheirOwnNotes(t *testing.T) {
	if (&note{}).writtenBy(first) {
		t.Error("a note without author belongs to nobody")
	}
}

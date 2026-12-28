package records

import (
	"context"
	"testing"

	"aphel/database"
	"aphel/fault"
	"aphel/record"
)

func TestProblemsFollowTheOrderOfTheKind(t *testing.T) {
	names := func(kind *Kind) string {
		var problems fault.Problems
		for _, key := range []string{"stage_id", "amount", "title", "lost_reason_id"} {
			problems.Check(key, "is wrong")
		}
		kind.sort(problems)
		joined := ""
		for _, problem := range problems {
			joined += problem.Field + " "
		}
		return joined
	}
	if sorted := names(&Kind{}); sorted != "amount lost_reason_id stage_id title " {
		t.Error(sorted)
	}
	if ordered := names(&Kind{Order: []string{"title", "amount"}}); ordered != "title amount stage_id lost_reason_id " {
		t.Error(ordered)
	}
}

func TestProblemsInsideAFieldKeepTheirOrder(t *testing.T) {
	var problems fault.Problems
	for _, key := range []string{"title", "links.2", "links.10", "amount"} {
		problems.Check(key, "is wrong")
	}
	(&Kind{}).sort(problems)
	expected := []string{"amount", "links.2", "links.10", "title"}
	for index, problem := range problems {
		if problem.Field != expected[index] {
			t.Errorf("%s instead of %s", problem.Field, expected[index])
		}
	}
}

func TestTheKindMayAnnounceItsOwnWrites(t *testing.T) {
	announced := 0
	kind := &Kind{Announce: func(context.Context, *database.Tx, *record.Write) error {
		announced++
		return nil
	}}
	write := &record.Write{Entity: &record.Entity{Type: "sample"}}
	for _, verb := range []string{createdVerb, updatedVerb} {
		if err := Announce(context.Background(), nil, kind, verb, write); err != nil {
			t.Fatal(err)
		}
	}
	if announced != 2 {
		t.Error(announced)
	}
}

func TestComputedChangesAreNotOfTheAuthor(t *testing.T) {
	entity := &record.Entity{Type: "sample"}
	w := &writing{
		kind: &Kind{Computed: []string{"base", "end"}}, before: record.Values{"title": "a", "base": 1.0, "end": "x"}, provided: []string{"end"},
		draft: &record.Draft{Entity: entity, Values: record.Values{"title": "b", "base": 2.0, "end": "y"}},
	}
	authored := w.authored()
	if len(authored) != 2 || authored[0].Field != "end" || authored[1].Field != "title" {
		t.Errorf("%+v", authored)
	}
}

func TestFieldsComputedByOtherModulesAreNotAudited(t *testing.T) {
	entity := &record.Entity{Type: "sample", Handler: &Kind{Kept: []string{"seen"}}, Fields: []record.Field{
		{Key: "title"}, {Key: "score", Computed: "SELECT 1", Module: "scoring"}, {Key: "size", Computed: "SELECT 2"},
	}}
	found := Between(entity, nil, record.Values{"title": "a", "score": int64(0), "size": int64(1), "seen": "x"})
	if len(found) != 2 || found[0].Field != "size" || found[1].Field != "title" {
		t.Errorf("%+v", found)
	}
}

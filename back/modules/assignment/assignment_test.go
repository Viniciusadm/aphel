package assignment

import (
	"slices"
	"testing"
	"time"

	"aphel/clock"
	"aphel/fault"
)

func turns(strategy Strategy, candidates []candidate, count int) (picked []string) {
	for turn := range count {
		picked = append(picked, candidates[pick(strategy, candidates, uint64(turn+1))].user)
	}
	return picked
}

func TestEachStrategyTakesTurns(t *testing.T) {
	for _, sample := range []struct {
		strategy   Strategy
		candidates []candidate
		expected   []string
	}{
		{roundRobin, []candidate{{user: "a"}, {user: "b"}, {user: "c"}}, []string{"a", "b", "c", "a", "b"}},
		{weighted, []candidate{{user: "a", weight: 3}, {user: "b", weight: 1}}, []string{"a", "b", "a", "a", "a"}},
		{leastLoaded, []candidate{{user: "a", load: 2}, {user: "b"}, {user: "c", load: 1}}, []string{"b", "c", "b", "a", "c"}},
	} {
		if picked := turns(sample.strategy, sample.candidates, len(sample.expected)); !slices.Equal(picked, sample.expected) {
			t.Errorf("%s: got %v, expected %v", sample.strategy, picked, sample.expected)
		}
	}
	if pick(roundRobin, nil, 1) != -1 {
		t.Error("nobody can be picked from an empty pool")
	}
}

func TestRoutesDecideWhoReceives(t *testing.T) {
	rule := &Rule{Routing: &Routing{Field: "origin", Fallback: toFieldTeam, Routes: []Route{{Values: []string{" Site "}}, {Values: []string{"3"}}}}}
	for _, sample := range []struct {
		value any
		kind  string
		route int
	}{
		{"SITE", byRoute, 0}, {3, byRoute, 1}, {[]any{"other", map[string]any{"value": "site"}}, byRoute, 0}, {"elsewhere", byFieldTeam, -1}, {nil, byNobody, -1}, {"  ", byNobody, -1},
	} {
		values, err := rule.routed(map[string]any{"origin": sample.value})
		if err != nil {
			t.Fatal(err)
		}
		found := rule.selects(values)
		if found.Kind != sample.kind || (found.Route != nil) != (sample.route >= 0) || found.Route != nil && *found.Route != sample.route {
			t.Errorf("%v: got %+v", sample.value, found)
		}
	}
	if (&Rule{}).selects(nil).Kind != byMembers {
		t.Error("a rule without routes uses its members")
	}
}

func TestAbsencesHaveAPeriod(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	at := func(hours int) *clock.Moment { return &clock.Moment{Time: now.Add(time.Duration(hours) * time.Hour)} }
	for _, sample := range []struct {
		member Member
		away   bool
	}{
		{Member{Away: true}, true}, {Member{AwayFrom: at(-1)}, false}, {Member{Away: true, AwayFrom: at(1)}, false},
		{Member{Away: true, AwayFrom: at(0), AwayUntil: at(1)}, true}, {Member{Away: true, AwayUntil: at(0)}, false},
	} {
		if away := sample.member.awayAt(now); away != sample.away {
			t.Errorf("%+v: %v", sample.member, away)
		}
	}
}

func TestInvalidRulesNameEveryProblem(t *testing.T) {
	const user = "0199c1f0-0000-7000-8000-000000000001"
	var problems fault.Problems
	parseMembers([]memberRequest{{UserID: "x"}, {UserID: user, Weight: new(uint32(0)), AwayFrom: new("yesterday")}, {UserID: user}}, &problems)
	(&routingRequest{Field: " ", Routes: []routeRequest{{Values: []string{" "}, Queue: true, UserIDs: []string{user}}}}).parse(&problems)
	var paths []string
	for _, problem := range problems {
		paths = append(paths, problem.Field)
	}
	expected := []string{"members.0.user_id", "members.1.weight", "members.1.away_from", "members.2.user_id", "routing.field", "routing.routes.0.values", "routing.routes.0.queue"}
	if !slices.Equal(paths, expected) {
		t.Errorf("got %v", paths)
	}
}

func TestCustomFieldsDoNotHideNativeOnes(t *testing.T) {
	values := flatten(map[string]any{"name": "Ana", "custom_fields": map[string]any{"name": "other", "origin": "site"}})
	if values["name"] != "Ana" || values["origin"] != "site" || len(values) != 2 {
		t.Errorf("got %v", values)
	}
}

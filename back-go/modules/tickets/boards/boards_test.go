package boards

import (
	"slices"
	"testing"
	"time"

	"aphel/contracts/sla"
)

var now = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func clockOf(id, level string, minutes int) sla.Clock {
	return sla.Clock{RecordID: id, Level: level, DueAt: now.Add(time.Duration(minutes) * time.Minute)}
}

func TestTheWorstDeadlineComesFirst(t *testing.T) {
	known := worst([]sla.Clock{clockOf("a", sla.Warning, 5), clockOf("a", sla.Breached, 50), clockOf("b", sla.Warning, 9), clockOf("b", sla.Warning, 3)})
	if known["a"].Level != sla.Breached || !known["b"].DueAt.Equal(now.Add(3*time.Minute)) {
		t.Errorf("%+v", known)
	}
	if found := urgentFirst([]string{"x", "b", "y", "a"}, known, 3); !slices.Equal(found, []string{"a", "b", "x"}) {
		t.Error(found)
	}
}

func TestLoadsOfTeams(t *testing.T) {
	fiscal, owner := "t1", "u"
	rows := map[string]*row{
		"a": {id: "a", team: &fiscal, owner: &owner, at: now.Add(-3 * time.Hour)}, "b": {id: "b", team: &fiscal, at: now.Add(-90 * time.Minute)}, "c": {id: "c", at: now},
	}
	breached := clockOf("c", sla.Breached, 0)
	loads := loadsOf(rows, deadlines{"c": &breached}, map[string]string{"t1": "Fiscal"}, now)
	if len(loads) != 2 || loads[0].TeamID != nil || loads[0].Breached != 1 {
		t.Fatalf("%+v", loads[0])
	}
	if load := loads[1]; *load.Team != "Fiscal" || load.Open != 2 || load.Unassigned != 1 || load.Oldest != 3 {
		t.Errorf("%+v", load)
	}
}

func TestAlerts(t *testing.T) {
	name := "Fiscal"
	loads := []*teamLoad{{Team: &name, Open: 12, Unassigned: 6, levels: levels{Breached: 2, Critical: 1}}, {Open: 4, Unassigned: 2}}
	var kinds []string
	for _, found := range alertsOf(loads) {
		kinds = append(kinds, found.Kind)
	}
	if !slices.Equal(kinds, []string{kindBreached, kindCritical, kindUnassigned, kindImbalance}) {
		t.Error(kinds)
	}
	if found := alertsOf([]*teamLoad{{Open: 50}}); len(found) != 0 {
		t.Error(found)
	}
}

func TestSummariesExpire(t *testing.T) {
	cache, text := &briefCache{known: map[string]summary{}}, "ok"
	cache.keep("a", now, &text)
	if found, known := cache.find("a", now.Add(briefLasts-time.Second)); !known || *found != text {
		t.Error("lost too soon")
	}
	if _, known := cache.find("a", now.Add(briefLasts)); known {
		t.Error("kept too long")
	}
	cache.keep("b", now.Add(briefLasts), nil)
	if len(cache.known) != 1 {
		t.Error("old summaries stay")
	}
}

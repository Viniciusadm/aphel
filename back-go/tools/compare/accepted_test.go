package main

import (
	"path/filepath"
	"testing"
)

func TestOnlyAcceptedDifferencesPass(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accepted.json")
	learning, err := loadAccepted(path, true)
	if err != nil {
		t.Fatal(err)
	}
	learning.scenario = "tasks"
	learning.split("worker", []Difference{{"audit_logs[3].changes.0.old", "a", "b"}, {"body.lines.2.12.text", "a", "b"}, {"status", "422 {}", "400 {}"}})
	if err := learning.save(); err != nil {
		t.Fatal(err)
	}
	kept, err := loadAccepted(path, false)
	if err != nil {
		t.Fatal(err)
	}
	kept.scenario = "tasks"
	for name, sample := range map[string]struct {
		title      string
		difference Difference
		refused    int
	}{
		"other position":     {"worker", Difference{"audit_logs[9].changes.12.old", "c", "d"}, 0},
		"positions in a row": {"worker", Difference{"body.lines.3.1.text", "c", "d"}, 0},
		"other column":       {"worker", Difference{"audit_logs[9].changes.12.new", "c", "d"}, 1},
		"same statuses":      {"worker", Difference{"status", "422 {1}", "400 {2}"}, 0},
		"other statuses":     {"worker", Difference{"status", "200 {}", "500 {}"}, 1},
		"another request":    {"sql", Difference{"status", "422 {}", "400 {}"}, 1},
	} {
		if refused, _ := kept.split(sample.title, []Difference{sample.difference}); len(refused) != sample.refused {
			t.Errorf("%s: %v", name, refused)
		}
	}
}

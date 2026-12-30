package service_catalog

import (
	"slices"
	"strings"
	"testing"

	"aphel/contracts/configuration"
	"aphel/contracts/services"
	"aphel/record"
)

func TestLines(t *testing.T) {
	if lines := linesOf(" a \r\n\n b", "c"); !slices.Equal(lines, []string{"a", "b", "c"}) {
		t.Errorf("%q", lines)
	}
	if joined(nil) != nil || *joined([]string{"a", "b"}) != "a\nb" {
		t.Error("wrong text")
	}
}

func TestDefaults(t *testing.T) {
	draft := &record.Draft{Values: record.Values{audience: services.ForBoth}}
	if err := fillDefaults(t.Context(), nil, draft); err != nil || draft.Values[audience] != services.ForBoth || draft.Values[requestable] != false {
		t.Error(draft.Values, err)
	}
}

func TestPackageServices(t *testing.T) {
	parsed, issue := configuration.ParseSection[[]packageService]([]any{map[string]any{"key": "a", "name": " A ", "tasks": []any{"x\ny"}}})
	if issue != nil {
		t.Fatal(issue)
	}
	index, err := configuration.LoadIndex(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	known, err := index.With(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if found := parsed[0].issues(known); len(found) != 0 {
		t.Errorf("%+v", found)
	}
	service := parsed[0].onto(services.Service{ID: "1", Archived: true})
	if service.Name != "A" || service.Audience != services.ForCustomers || service.Priority != record.Normal || len(service.Tasks) != 2 || service.Archived {
		t.Errorf("%+v", service)
	}
	team, wrong := "x", "z"
	broken := packageService{Priority: "p", Execution: "e", Audience: &wrong, Team: &team, Tasks: []string{strings.Repeat("a", longestLine+1)}}
	var codes []string
	for _, found := range broken.issues(known) {
		codes = append(codes, found.Code)
	}
	if !slices.Equal(codes, []string{"unknown_team", "invalid_priority", "invalid_execution_mode", "invalid_audience", "invalid_tasks"}) {
		t.Error(codes)
	}
}

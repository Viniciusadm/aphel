package bulk_actions

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"aphel/fault"
	"aphel/payload"
	"aphel/record"
)

func decoded(t *testing.T, written string) any {
	t.Helper()
	var content any
	if err := payload.Decode([]byte(written), &content); err != nil {
		t.Fatal(err)
	}
	return content
}

func TestActionsAcceptOnlyTheirKeys(t *testing.T) {
	for _, wrong := range []string{`3`, `{}`, `{"action":"zz"}`, `{"action":"add_tag"}`, `{"action":"add_tag","tag_id":1}`, `{"action":"set_field","field":"a","custom":true}`} {
		var sent action
		if sent.Accept(decoded(t, wrong)) == nil {
			t.Error(wrong, "was accepted")
		}
	}
	var sent, saved action
	if err := sent.Accept(decoded(t, `{"action":"set_field","field":"amount","value":3}`)); err != nil {
		t.Fatal(err)
	}
	sent.Custom = true
	written, err := json.Marshal(sent)
	if err == nil {
		err = json.Unmarshal(written, &saved)
	}
	if err != nil || !saved.Custom || saved.Field != "amount" {
		t.Error(string(written), saved, err)
	}
}

func TestSelectionsAreExclusiveAndUnique(t *testing.T) {
	first, second := "01900000-0000-7000-8000-000000000001", "01900000-0000-7000-8000-000000000002"
	ids := []string{second, " " + first, second}
	picked, err := (&selectionRequest{IDs: &ids}).selection()
	if err != nil || !slices.Equal(picked.IDs, []string{second, first}) {
		t.Error(picked, err)
	}
	later := "later"
	for _, wrong := range []selectionRequest{{}, {IDs: &ids, Query: &queryRequest{}}, {IDs: &[]string{"x"}}, {Query: &queryRequest{Archived: &later}}} {
		if _, err := wrong.selection(); err == nil {
			t.Errorf("%+v was accepted", wrong)
		}
	}
}

func TestOutcomesOfFailures(t *testing.T) {
	for _, known := range []struct {
		failure                error
		outcome, code, message string
	}{
		{fault.Field("invalid", "name", "is required"), skippedItem, "invalid_fields", "name: is required"},
		{fault.New(fault.Validation, "", "wrong"), skippedItem, "validation_failed", "wrong"},
		{fault.New(fault.Forbidden, "", "no"), skippedItem, "permission_denied", "no"},
		{fault.New(fault.Conflict, "busy", "later"), skippedItem, "busy", "later"},
		{fault.New(fault.Conflict, "busy", "later").WithDetails(1), failedItem, "internal_error", "later"},
		{errors.New("boom"), failedItem, "internal_error", genericFailure},
	} {
		found := outcomeOf("1", known.failure)
		if found.Outcome != known.outcome || *found.Code != known.code || *found.Message != known.message {
			t.Errorf("%v: %s %s %s", known.failure, found.Outcome, *found.Code, *found.Message)
		}
	}
	if found := outcomeOf("1", nil); found.Outcome != succeededItem || found.Code != nil {
		t.Error(found)
	}
}

func TestBodiesOfActions(t *testing.T) {
	entity := &record.Entity{Type: "custom.contract", Bulk: []string{"owner_id"}}
	owner := action{Kind: assignOwner, Target: "1"}
	if body, err := owner.body(entity); err != nil || body["owner_id"] != "1" {
		t.Error(body, err)
	}
	for _, wrong := range []action{{Kind: setField, Field: "name", Value: "x"}, {Kind: setField, Field: "owner_id", Value: []any{}}} {
		if _, err := wrong.body(entity); err == nil {
			t.Error(wrong, "was accepted")
		}
	}
	blank := action{Kind: setField, Field: "owner_id", Value: " "}
	if body, err := blank.body(entity); err != nil || body["owner_id"] != nil {
		t.Error(body, err)
	}
}

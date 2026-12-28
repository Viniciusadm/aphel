package workflow

import (
	"errors"
	"testing"

	"aphel/change"
	contract "aphel/contracts/workflow"
	"aphel/fault"
	"aphel/record"
)

func TestStageIsKept(t *testing.T) {
	entity := &record.Entity{Type: "custom.thing", Traits: record.Traits{"workflow.staged": map[string]any{"stage_field": "stage"}}}
	mapping, _ := contract.MappingOf(entity)
	removed := &record.Write{Entity: entity, Mode: record.Updating, Changes: []change.Field{{Field: "custom_fields.stage", Old: "01a2bb09-1ee0-73f3-aa65-3ea80dc3e643"}}}
	var refused *fault.Error
	if err := checkKept(&mapping, removed); !errors.As(err, &refused) {
		t.Error(err)
	}
	removed.Changes[0].Old = nil
	if err := checkKept(&mapping, removed); err != nil {
		t.Error(err)
	}
}

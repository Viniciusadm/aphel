package change

import (
	"slices"
	"testing"
)

func TestPluginExecutionsRefuseCycles(t *testing.T) {
	first, err := PluginExecution(nil, "a", "route", nil)
	if err != nil || first.CorrelationID != first.ID || first.ParentID != nil {
		t.Fatalf("%+v, %v", first, err)
	}
	second, err := PluginExecution(first, "b", "hook", nil)
	if err != nil || !slices.Equal(second.Chain, []string{"a", "b"}) || second.CorrelationID != first.ID || second.Depth != 1 {
		t.Fatalf("%+v, %v", second, err)
	}
	if _, err := PluginExecution(second, "a", "hook", nil); err == nil {
		t.Error("a plugin called itself through another plugin")
	}
	if !slices.Equal(first.Chain, []string{"a"}) {
		t.Error("the parent chain changed")
	}
	again, err := second.Continue("a")
	if err != nil || !slices.Equal(again.Chain, []string{"a"}) || *again.ParentID != second.ID {
		t.Errorf("%+v, %v", again, err)
	}
}

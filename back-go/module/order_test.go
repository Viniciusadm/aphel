package module

import (
	"strings"
	"testing"
)

func TestInOrder(t *testing.T) {
	ordered, err := inOrder([]Module{{Key: "b"}, {Key: "a", Requires: []string{"c"}}, {Key: "c", After: []string{"d", "missing"}}, {Key: "d"}, {Key: "kernel"}})
	var keys []string
	for _, one := range ordered {
		keys = append(keys, one.Key)
	}
	if got := strings.Join(keys, " "); err != nil || got != "kernel b d c a" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := inOrder([]Module{{Key: "a", Requires: []string{"b"}}, {Key: "b", After: []string{"a"}}}); err == nil {
		t.Error("a cycle was accepted")
	}
	if _, err := inOrder([]Module{{Key: "a"}, {Key: "a"}}); err == nil {
		t.Error("a repeated module was accepted")
	}
}

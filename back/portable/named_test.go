package portable

import (
	"context"
	"testing"

	"aphel/contracts/configuration"
)

func TestNames(t *testing.T) {
	var issues Issues
	seen := map[string]bool{}
	for _, name := range []string{"Ação", " acao ", "", "abcdefg"} {
		issues.Name(name, "name", 6, seen)
	}
	if len(issues) != 3 || issues[0].Code != "duplicated_name" || issues[1].Code != "invalid_name" || issues[2].Message != "must have between 1 and 6 characters" {
		t.Errorf("%+v", issues)
	}
}

func TestReferences(t *testing.T) {
	type entry struct {
		Key string `json:"key"`
	}
	known := References("x.y", "things", func(written *entry) string { return written.Key }, func(context.Context) ([]entry, []configuration.Keyed, error) {
		return nil, []configuration.Keyed{{ID: "1", Key: "a"}}, nil
	})
	if keys := known.PackageKeys(&configuration.Package{Sections: map[string]any{"things": []any{map[string]any{"key": "b"}}}}); len(keys) != 1 || keys[0] != "b" {
		t.Error(keys)
	}
	if keys, err := known.Keys(t.Context()); err != nil || keys["1"] != "a" {
		t.Error(keys, err)
	}
}

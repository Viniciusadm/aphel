package module

import (
	"context"
	"testing"

	"aphel/fault"
)

func TestAnExtensionDeclaredByAddressIsNotLost(t *testing.T) {
	type rule struct{ name string }
	ctx := running(t, []string{"a"}, Module{Key: "a", Extensions: []any{&rule{"one"}}})
	if found, err := Extensions[*rule](ctx); err != nil || len(found) != 1 {
		t.Errorf("%v, %v", found, err)
	}
	if _, err := Extensions[rule](ctx); err == nil {
		t.Error("an extension read by value and declared by address was ignored")
	}
}

func TestProvidersAndContributions(t *testing.T) {
	source := PluginContributions(func(_ context.Context, point string) ([]Contribution, error) {
		return []Contribution{{Plugin: "pack", Point: point, Name: "one"}}, nil
	})
	tag := &Reference{Kind: "hello.tag", Exists: func(_ context.Context, id string) (bool, error) { return Exists(fault.New(fault.NotFound, "", id)) }}
	ctx := running(t, []string{"a"}, Module{Key: "a", Extensions: []any{source, tag}})
	if found, err := Contributions(ctx, "hello.point"); err != nil || len(found) != 1 || found[0].Point != "hello.point" {
		t.Errorf("%+v, %v", found, err)
	}
	known, err := FindReference(ctx, "hello.tag")
	if err != nil || known != tag {
		t.Fatal(known, err)
	}
	if key, err := known.Key(ctx, "x"); err != nil || key != "" {
		t.Errorf("%q, %v", key, err)
	}
	if _, err := Require[PluginHooks](ctx, "hello_unavailable", "off"); !fault.Is(err, "hello_unavailable") {
		t.Errorf("%v", err)
	}
	if _, err := Exists(fault.New(fault.Internal, "", "broken")); err == nil {
		t.Error("an internal failure was hidden")
	}
}

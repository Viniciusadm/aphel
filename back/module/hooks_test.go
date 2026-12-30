package module

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"aphel/access"
	"aphel/database"
	"aphel/tenant"
)

type greeting struct {
	Name string `json:"name"`
}

var (
	greet    = Operation[greeting, string]{Key: "hello.greet"}
	greeted  = &Hook[greeting]{Key: "hello.greeted", Kind: Filter}
	addition = func(text string) func(context.Context, *database.Tx, *greeting) error {
		return func(_ context.Context, _ *database.Tx, subject *greeting) error {
			subject.Name += text
			return nil
		}
	}
)

func running(t *testing.T, enabled []string, modules ...Module) context.Context {
	t.Helper()
	app, err := NewApp(modules...)
	if err != nil {
		t.Fatal(err)
	}
	ctx := access.With(With(tenant.With(t.Context(), &tenant.Tenant{ID: t.Name()}), app), access.System())
	known, err := states.In(ctx)
	if err != nil {
		t.Fatal(err)
	}
	known.current = &State{Modules: enabled, loaded: time.Now().Add(time.Hour)}
	return ctx
}

func TestHooksRunByPriorityInEnabledModules(t *testing.T) {
	ctx := running(t, []string{"a", "b"},
		Module{Key: "a", Extensions: []any{greeted.On(20, addition(" last"))}},
		Module{Key: "b", Extensions: []any{greeted.On(UsualPriority, addition(" first"))}},
		Module{Key: "c", Extensions: []any{greeted.On(1, addition(" never"))}})
	subject := greeting{"x"}
	if err := greeted.Run(ctx, nil, &subject); err != nil || subject.Name != "x first last" {
		t.Errorf("%q, %v", subject.Name, err)
	}
}

func TestOperations(t *testing.T) {
	declared := Module{Key: "hello", Extensions: []any{Handle(greet, Spec{}, func(_ context.Context, input greeting) (string, error) { return "hi " + input.Name, nil })}}
	ctx := running(t, []string{"hello"}, declared)
	if answer, err := greet.Call(ctx, greeting{"Ana"}); err != nil || answer != "hi Ana" {
		t.Errorf("%q, %v", answer, err)
	}
	entry, err := FindOperation(ctx, greet.Key)
	if err != nil || entry == nil {
		t.Fatal("not found", err)
	}
	if answer, err := entry.Invoke(ctx, json.RawMessage(`{"name":"Bia"}`)); err != nil || answer != "hi Bia" {
		t.Errorf("%v, %v", answer, err)
	}
	if _, err := entry.Invoke(ctx, json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "invalid operation input: missing field `name`") {
		t.Errorf("%v", err)
	}
	if _, err := greet.Call(running(t, nil, declared), greeting{}); err == nil || !strings.Contains(err.Error(), "no enabled provider for operation `hello.greet`") {
		t.Errorf("%v", err)
	}
}

func TestContractsOwnTheirKeys(t *testing.T) {
	key := ContractKey{Key: "hello.greet", Kind: OperationKey}
	for _, wrong := range [][]Contract{{{Name: "other", Version: "1.0.0", Keys: []ContractKey{key}}}, {{Name: "hello", Version: "1.0.0"}, {Name: "hello", Version: "1.1.0"}}} {
		if _, err := NewApp(Module{Key: "a", Contracts: wrong}); err == nil {
			t.Errorf("accepted %+v", wrong)
		}
	}
	shared := []Contract{{Name: "hello", Version: "1.0.0", Keys: []ContractKey{key}}}
	if _, err := NewApp(Module{Key: "a", Contracts: shared}, Module{Key: "b", Contracts: shared}); err != nil {
		t.Errorf("two modules may implement one contract: %v", err)
	}
	app, err := NewApp(Module{Key: "a", Contracts: []Contract{{Name: "hello", Version: "2.1.0", Keys: []ContractKey{key}}}})
	if err != nil || !app.Provides("hello@2") || app.Provides("hello@1") {
		t.Error("requirement", err)
	}
}

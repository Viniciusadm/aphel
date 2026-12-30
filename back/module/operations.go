package module

import (
	"context"
	"encoding/json"
	"fmt"

	"aphel/access"
	"aphel/fault"
	"aphel/field"
	"aphel/payload"
)

const CodeContractUnavailable = "contract_unavailable"

type Effect string

const (
	Reads    Effect = "read"
	Writes   Effect = "write"
	External Effect = "external"
)

type ReferenceCheck struct {
	Field string
	Kind  string
}

type AutomationBinding struct {
	Action        string
	Label         string
	Config        any
	Reference     *ReferenceCheck
	Trait         string
	CustomRecords bool
	Permission    access.Permission
}

type Target struct {
	RecordType string
	Trait      string
}

type Spec struct {
	Description string
	Permission  access.Permission
	Effect      Effect
	Target      *Target
	Idempotent  bool
	Durable     bool
	Bulk        bool
	AI          bool
	Party       bool
	Automation  *AutomationBinding
	Input       any
	Output      any
	Labels      field.Labels
}

type Operation[I, O any] struct{ Key string }

type OperationEntry struct {
	Key    string
	Spec   Spec
	Invoke func(ctx context.Context, input json.RawMessage) (any, error)
	typed  any
}

func Handle[I, O any](operation Operation[I, O], spec Spec, run func(context.Context, I) (O, error)) *OperationEntry {
	guarded := func(ctx context.Context, input I) (output O, err error) {
		if spec.Permission != "" {
			if err := access.Require(ctx, spec.Permission); err != nil {
				return output, err
			}
		}
		return run(ctx, input)
	}
	return &OperationEntry{Key: operation.Key, Spec: spec, typed: guarded, Invoke: func(ctx context.Context, content json.RawMessage) (any, error) {
		var input I
		if spec.Permission != "" {
			if err := access.Require(ctx, spec.Permission); err != nil {
				return nil, err
			}
		}
		if err := payload.DecodeValues(content, &input, "operation input"); err != nil {
			return nil, err
		}
		return run(ctx, input)
	}}
}

func FindOperation(ctx context.Context, key string) (*OperationEntry, error) {
	declared, err := Extensions[*OperationEntry](ctx)
	if err != nil {
		return nil, err
	}
	for _, known := range declared {
		if known.Key == key {
			return known, nil
		}
	}
	return nil, nil
}

func RequireOperation(ctx context.Context, key string) (*OperationEntry, error) {
	found, err := FindOperation(ctx, key)
	if err == nil && found == nil {
		err = fault.New(fault.Unavailable, CodeContractUnavailable, fmt.Sprintf("no enabled provider for operation `%s`", key))
	}
	return found, err
}

func (o Operation[I, O]) Available(ctx context.Context) (bool, error) {
	found, err := FindOperation(ctx, o.Key)
	return found != nil, err
}

func (o Operation[I, O]) Call(ctx context.Context, input I) (output O, err error) {
	found, err := RequireOperation(ctx, o.Key)
	if err != nil {
		return output, err
	}
	if found.typed == nil {
		return output, found.exchange(ctx, input, &output)
	}
	run, ok := found.typed.(func(context.Context, I) (O, error))
	if !ok {
		return output, fault.New(fault.Internal, "", fmt.Sprintf("operation `%s` is handled with other types", o.Key))
	}
	return run(ctx, input)
}

func (e *OperationEntry) Send(ctx context.Context, input any) (any, error) {
	written, err := payload.Encode(input)
	if err != nil {
		return nil, err
	}
	return e.Invoke(ctx, written)
}

func (e *OperationEntry) exchange(ctx context.Context, input, output any) error {
	answered, err := e.Send(ctx, input)
	if err != nil {
		return err
	}
	if err := payload.Convert(answered, output); err != nil {
		return fault.New(fault.Internal, "", fmt.Sprintf("operation `%s` answered an unexpected output: %s", e.Key, err))
	}
	return nil
}

func (a *App) checkOperations() error {
	known := map[string]string{}
	for _, declared := range a.modules {
		for _, extension := range declared.Extensions {
			entry, ok := extension.(*OperationEntry)
			if !ok {
				continue
			}
			switch {
			case known[entry.Key] != "":
				return fmt.Errorf("operation %s: declared by %s and %s", entry.Key, known[entry.Key], declared.Key)
			case entry.Spec.Permission != "" && !entry.Spec.Permission.Valid():
				return fmt.Errorf("operation %s: invalid permission %q", entry.Key, entry.Spec.Permission)
			case entry.Spec.AI && (entry.Spec.Input == nil || len(entry.Spec.Labels) == 0):
				return fmt.Errorf("operation %s: exposed to AI without an input schema and labels", entry.Key)
			}
			known[entry.Key] = declared.Key
		}
	}
	return nil
}

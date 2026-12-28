package module

import (
	"cmp"
	"context"
	"slices"

	"aphel/database"
)

type HookKind string

const (
	Veto   HookKind = "veto"
	Filter HookKind = "filter"
	Action HookKind = "action"
)

const (
	UsualPriority  = 10
	PluginPriority = 50
)

type Hook[A any] struct {
	Key         string
	Args        string
	Kind        HookKind
	Description string
}

type handler[A any] struct {
	hook     *Hook[A]
	priority int
	run      func(context.Context, *database.Tx, *A) error
}

func (h *Hook[A]) On(priority int, run func(context.Context, *database.Tx, *A) error) any {
	return &handler[A]{h, priority, run}
}

func (h *Hook[A]) handlers(ctx context.Context) ([]*handler[A], error) {
	declared, err := Extensions[*handler[A]](ctx)
	if err != nil {
		return nil, err
	}
	matching := slices.DeleteFunc(declared, func(known *handler[A]) bool { return known.hook != h })
	slices.SortStableFunc(matching, func(left, right *handler[A]) int { return cmp.Compare(left.priority, right.priority) })
	return matching, nil
}

func (h *Hook[A]) Used(ctx context.Context) (bool, error) {
	found, err := h.handlers(ctx)
	return len(found) > 0, err
}

func (h *Hook[A]) Run(ctx context.Context, tx *database.Tx, subject *A) error {
	found, err := h.handlers(ctx)
	if err != nil {
		return err
	}
	for _, known := range found {
		if err := known.run(ctx, tx, subject); err != nil {
			return err
		}
	}
	return nil
}

type PluginHook struct {
	Key         string
	RecordType  string
	Kind        HookKind
	Description string
}

type PluginCall struct {
	Hook       string
	RecordType string
	RecordID   string
	Values     any
}

type PluginHooks interface {
	Subscribed(ctx context.Context, hook, recordType string) (bool, error)
	Dispatch(ctx context.Context, tx *database.Tx, call PluginCall) ([]map[string]any, error)
}

func Forward(ctx context.Context, tx *database.Tx, call PluginCall, values func() any) ([]map[string]any, error) {
	runtimes, err := Extensions[PluginHooks](ctx)
	if err != nil {
		return nil, err
	}
	var patches []map[string]any
	for _, runtime := range runtimes {
		subscribed, err := runtime.Subscribed(ctx, call.Hook, call.RecordType)
		if err != nil {
			return nil, err
		}
		if !subscribed {
			continue
		}
		if call.Values == nil {
			call.Values = values()
		}
		answered, err := runtime.Dispatch(ctx, tx, call)
		if err != nil {
			return nil, err
		}
		patches = append(patches, answered...)
	}
	return patches, nil
}

type Forwarding[A any] struct {
	Hook       PluginHook
	RecordID   func(*A) string
	RecordType func(*A) string
	Values     func(*A) any
	Apply      func(*A, []map[string]any) error
}

func (h *Hook[A]) Forward(to Forwarding[A]) []any {
	run := func(ctx context.Context, tx *database.Tx, subject *A) error {
		call := PluginCall{Hook: to.Hook.Key, RecordType: to.Hook.RecordType, RecordID: to.RecordID(subject)}
		if to.RecordType != nil {
			call.RecordType = cmp.Or(to.RecordType(subject), call.RecordType)
		}
		patches, err := Forward(ctx, tx, call, func() any { return to.Values(subject) })
		if err != nil || to.Apply == nil || len(patches) == 0 {
			return err
		}
		return to.Apply(subject, patches)
	}
	return []any{to.Hook, h.On(PluginPriority, run)}
}

package wasm_runtime

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/database"
	"aphel/jobs"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/guest"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const emptyObject = "{}"

var modes = map[record.Mode]string{record.Creating: "create", record.Updating: "update"}

func subscribers(ctx context.Context, hook, kind string) ([]*catalog.Plugin, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	return current.Subscribers(hook, kind), nil
}

func callFor(ctx context.Context, hook string, subject change.Ref) (*guest.HookCall, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return &guest.HookCall{
		Hook: hook, RecordType: subject.Type, RecordID: subject.ID, Actor: guest.ActorIn(scope), Values: emptyObject, Custom: emptyObject,
	}, nil
}

func saving(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	plugins, err := subscribers(ctx, manifest.Saving, draft.Entity.Type)
	if err != nil {
		return err
	}
	for _, plugin := range plugins {
		wanted, err := callFor(ctx, manifest.Saving, draft.Record)
		if err != nil {
			return err
		}
		mode := modes[draft.Mode]
		wanted.Mode = &mode
		if wanted.Values, err = written(draft.Values); err != nil {
			return err
		}
		if wanted.Custom, err = written(draft.Custom); err != nil {
			return err
		}
		outcome, err := guest.OnHook(ctx, tx, plugin, wanted)
		if err != nil {
			return err
		}
		draft.Values = patched(draft.Values, outcome.Values)
		draft.Custom = patched(draft.Custom, outcome.Custom)
	}
	return nil
}

func written(values any) (string, error) {
	content, err := payload.Encode(values)
	if string(content) == "null" {
		return emptyObject, err
	}
	return string(content), err
}

func patched(values record.Values, patch string) record.Values {
	var added record.Values
	if payload.Decode([]byte(patch), &added) != nil || len(added) == 0 {
		return values
	}
	merged := maps.Clone(values)
	if merged == nil {
		merged = record.Values{}
	}
	maps.Copy(merged, added)
	return merged
}

func changesOf(write *record.Write) ([]guest.Change, error) {
	changes := make([]guest.Change, len(write.Changes))
	for index, one := range write.Changes {
		old, err := payload.Encode(one.Old)
		if err != nil {
			return nil, err
		}
		updated, err := payload.Encode(one.New)
		if err != nil {
			return nil, err
		}
		changes[index] = guest.Change{Field: one.Field, Old: string(old), New: string(updated)}
	}
	return changes, nil
}

func onWrite(hook string) record.WriteHook {
	return func(ctx context.Context, tx *database.Tx, write *record.Write) error {
		plugins, err := subscribers(ctx, hook, write.Entity.Type)
		if err != nil || len(plugins) == 0 {
			return err
		}
		wanted, err := callFor(ctx, hook, write.Record)
		if err != nil {
			return err
		}
		mode := modes[write.Mode]
		wanted.Mode = &mode
		if wanted.Changes, err = changesOf(write); err != nil {
			return err
		}
		if wanted.Values, err = written(write.Values); err != nil {
			return err
		}
		return notifyAll(ctx, tx, plugins, wanted)
	}
}

func onRemoval(hook string) record.RemoveHook {
	return func(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
		plugins, err := subscribers(ctx, hook, entity.Type)
		if err != nil || len(plugins) == 0 {
			return err
		}
		wanted, err := callFor(ctx, hook, subject)
		if err != nil {
			return err
		}
		return notifyAll(ctx, tx, plugins, wanted)
	}
}

func notifyAll(ctx context.Context, tx *database.Tx, plugins []*catalog.Plugin, wanted *guest.HookCall) error {
	for _, plugin := range plugins {
		if _, err := guest.OnHook(ctx, tx, plugin, wanted); err != nil {
			return err
		}
	}
	return nil
}

var pluginHooks = &record.Hooks{
	Priority: module.PluginPriority, Saving: saving, Validating: onWrite(manifest.Validating), Saved: saved,
	Deleting: onRemoval(manifest.Deleting), Archiving: onRemoval(manifest.Archiving), Deleted: onRemoval(manifest.Deleted),
	Restored: onRemoval(manifest.Restored), Purged: onRemoval(manifest.Purged),
}

type committedChange struct {
	Field string `json:"field"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

type committedWrite struct {
	RecordType string               `json:"record_type"`
	RecordID   string               `json:"record_id"`
	Mode       string               `json:"mode"`
	ActorType  string               `json:"actor_type"`
	ActorID    *string              `json:"actor_id"`
	Values     json.RawMessage      `json:"values"`
	Changes    []committedChange    `json:"changes"`
	State      records.State        `json:"state"`
	Authority  *authority.Authority `json:"authority"`
}

var savedHook = onWrite(manifest.Saved)

func saved(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if err := savedHook(ctx, tx, write); err != nil {
		return err
	}
	plugins, err := subscribers(ctx, manifest.Committed, write.Entity.Type)
	if err != nil {
		return err
	}
	parent := change.From(ctx).Execution
	for _, plugin := range plugins {
		if parent != nil && slices.Contains(parent.Chain, plugin.Key) {
			continue
		}
		if err := keepCommitted(ctx, tx, plugin, write); err != nil {
			return err
		}
	}
	return nil
}

func keepCommitted(ctx context.Context, tx *database.Tx, plugin *catalog.Plugin, write *record.Write) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	actor := change.ActorOf(scope)
	kept := committedWrite{
		RecordType: write.Record.Type, RecordID: write.Record.ID, Mode: modes[write.Mode], ActorType: actor.Kind, ActorID: actor.ID,
		Changes: []committedChange{}, State: records.Described(tx, write.Record),
	}
	kept.State.Phase, kept.State.Persisted = manifest.Committed, kept.State.Proposed
	for _, one := range write.Changes {
		kept.Changes = append(kept.Changes, committedChange{one.Field, one.Old, one.New})
	}
	if kept.Values, err = payload.Encode(write.Values); err != nil {
		return err
	}
	narrowed, err := guest.ScopeFor(ctx, plugin)
	if err != nil {
		return err
	}
	if kept.Authority, err = authority.Of(ctx, narrowed); err != nil {
		return err
	}
	execution, err := change.PluginExecution(change.From(ctx).Execution, plugin.Key, "committed", scope)
	if err != nil {
		return err
	}
	source := "committed:" + kept.State.OperationID + ":" + write.Record.Type + ":" + write.Record.ID
	return begin(ctx, tx, committedJob, source, plugin.Key, kept, execution)
}

func begin(ctx context.Context, tx *database.Tx, kind, source, plugin string, input any, execution *change.Execution) error {
	content, err := payload.Encode(input)
	if err != nil {
		return err
	}
	id := execution.ID
	added, err := store.RecordExecution(ctx, tx, &store.Execution{ID: id, Plugin: plugin, Source: source, Input: content, Execution: execution})
	if err != nil {
		return err
	}
	if !added {
		known, err := store.ExecutionOf(ctx, tx, plugin, source)
		if err != nil {
			return err
		}
		id = known.ID
	}
	_, err = jobs.Enqueue(ctx, tx, jobs.Job{Kind: kind, Payload: executionRef{id}, UniqueKey: kind + ":" + id})
	return err
}

type dispatcher struct{}

var _ module.PluginHooks = dispatcher{}

func (dispatcher) Subscribed(ctx context.Context, hook, kind string) (bool, error) {
	plugins, err := subscribers(ctx, hook, kind)
	return len(plugins) > 0, err
}

func (dispatcher) Dispatch(ctx context.Context, tx *database.Tx, wanted module.PluginCall) ([]map[string]any, error) {
	plugins, err := subscribers(ctx, wanted.Hook, wanted.RecordType)
	if err != nil || len(plugins) == 0 {
		return nil, err
	}
	call, err := callFor(ctx, wanted.Hook, change.Ref{Type: wanted.RecordType, ID: wanted.RecordID})
	if err != nil {
		return nil, err
	}
	if call.Values, err = written(wanted.Values); err != nil {
		return nil, err
	}
	_, patches, err := guest.RunSubscribers(ctx, tx, plugins, call)
	return patches, err
}

package guest

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	codePatchInvalid = "plugin_hook_patch_invalid"
	codeNotWritable  = "plugin_field_not_writable"
)

type hookState struct {
	records.State
	EffectsAllowed bool `json:"effects_allowed"`
}

type hookRun struct {
	*call
	hook   HookCall
	entity *record.Entity
	state  hookState
}

func enteredAgain(ctx context.Context, plugin string) bool {
	parent := change.From(ctx).Execution
	return parent != nil && slices.Contains(parent.Chain, plugin)
}

func hookContext(ctx context.Context, plugin *catalog.Plugin, started *call) (context.Context, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	narrow, err := ScopeFor(ctx, plugin)
	if err != nil {
		return nil, err
	}
	parent := change.From(ctx).Execution
	if parent == nil || parent.Executor != plugin.Key && !slices.Contains(parent.Chain, plugin.Key) {
		if ctx, err = started.started(ctx, "hook", true, scope); err != nil {
			return nil, err
		}
	}
	return access.With(ctx, narrow), nil
}

func OnHook(ctx context.Context, tx *database.Tx, plugin *catalog.Plugin, wanted *HookCall) (*HookOutcome, error) {
	started := &hookRun{hook: *wanted, call: &call{
		plugin: plugin, inHook: true, readOnly: enteredAgain(ctx, plugin.Key) && wanted.Hook != manifest.Committed,
	}}
	ctx, err := hookContext(ctx, plugin, started.call)
	if err != nil {
		return nil, err
	}
	started.hook.Changes = filled(slices.Clone(wanted.Changes))
	if err := started.describe(ctx, tx); err != nil {
		return nil, err
	}
	outcome := &HookOutcome{}
	if err := started.run(ctx, hookTime, "on-hook", outcome, started.hook); err != nil {
		return nil, err
	}
	if wanted.Hook == manifest.Saving {
		if err := started.checkPatches(ctx, outcome); err != nil {
			return nil, err
		}
	}
	_, err = keepEffects(ctx, tx, started.effects)
	return outcome, err
}

func (h *hookRun) describe(ctx context.Context, tx *database.Tx) error {
	subject := change.Ref{Type: h.hook.RecordType, ID: h.hook.RecordID}
	h.state = hookState{State: records.Described(tx, subject), EffectsAllowed: !h.readOnly}
	h.state.Phase = h.hook.Hook
	if h.hook.RecordType != "" {
		if err := h.redact(ctx); err != nil {
			return err
		}
	}
	written, err := payload.Encode(h.state)
	h.call.state = written
	return err
}

func (h *hookRun) redact(ctx context.Context) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	if h.entity, err = registry.Require(h.hook.RecordType); err != nil {
		return err
	}
	redaction, err := fields.RedactionFor(ctx, h.entity)
	if err != nil {
		return err
	}
	written := record.Snapshot{Values: decoded(h.hook.Values), Custom: decoded(h.hook.Custom)}
	if h.hook.Hook == manifest.Saving {
		h.state.Proposed = merged(h.state.Before, &written)
	}
	for _, snapshot := range []**record.Snapshot{&h.state.Before, &h.state.Proposed, &h.state.Persisted} {
		*snapshot = without(redaction, *snapshot)
	}
	h.hook.Changes = slices.DeleteFunc(h.hook.Changes, func(changed Change) bool { return redaction.Hides(changed.Field) })
	visible := without(redaction, &written)
	values, err := payload.Encode(visible.Values)
	if err != nil {
		return err
	}
	custom, err := payload.Encode(visible.Custom)
	h.hook.Values, h.hook.Custom = string(values), string(custom)
	return err
}

func decoded(written string) record.Values {
	values := record.Values{}
	if payload.Decode([]byte(written), &values) != nil || values == nil {
		return record.Values{}
	}
	return values
}

func merged(before, written *record.Snapshot) *record.Snapshot {
	proposed := &record.Snapshot{Values: record.Values{}, Custom: record.Values{}}
	if before != nil {
		maps.Copy(proposed.Values, before.Values)
		maps.Copy(proposed.Custom, before.Custom)
	}
	maps.Copy(proposed.Values, written.Values)
	maps.Copy(proposed.Custom, written.Custom)
	return proposed
}

func without(redaction *fields.Redaction, snapshot *record.Snapshot) *record.Snapshot {
	if snapshot == nil || redaction.Empty() {
		return snapshot
	}
	flat, custom := record.Values{}, record.Values{}
	maps.Copy(flat, snapshot.Values)
	maps.Copy(custom, snapshot.Custom)
	flat[fields.CustomPrefix] = custom
	redaction.Apply(flat)
	delete(flat, fields.CustomPrefix)
	return &record.Snapshot{Record: snapshot.Record, Values: flat, Custom: custom}
}

func (h *hookRun) checkPatches(ctx context.Context, outcome *HookOutcome) error {
	var set *fields.Set
	for _, written := range []string{outcome.Values, outcome.Custom} {
		var patch map[string]json.RawMessage
		if json.Unmarshal([]byte(written), &patch) != nil || patch == nil {
			return fault.New(fault.Validation, codePatchInvalid, "hook patches must be JSON objects")
		}
		for _, key := range slices.Sorted(maps.Keys(patch)) {
			if set == nil {
				var err error
				if set, err = fields.Visible(ctx, h.entity); err != nil {
					return err
				}
			}
			known := set.Find(key)
			if known == nil || !known.Definition.Active || known.Access != fields.Editable {
				return fault.Newf(fault.Forbidden, codeNotWritable, "the hook cannot change field %s", key)
			}
		}
	}
	return nil
}

func RunSubscribers(ctx context.Context, tx *database.Tx, subscribers []*catalog.Plugin, wanted *HookCall) (string, []map[string]any, error) {
	current := *wanted
	var patches []map[string]any
	for _, plugin := range subscribers {
		outcome, err := OnHook(ctx, tx, plugin, &current)
		if err != nil {
			return "", nil, err
		}
		patch := decoded(outcome.Values)
		if len(patch) == 0 {
			continue
		}
		values := decoded(current.Values)
		maps.Copy(values, patch)
		written, err := payload.Encode(values)
		if err != nil {
			return "", nil, err
		}
		current.Values, patches = string(written), append(patches, patch)
	}
	return current.Values, patches, nil
}

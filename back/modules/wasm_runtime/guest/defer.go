package guest

import (
	"context"
	"encoding/json"
	"reflect"

	"aphel/authority"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/modules/wasm_runtime/store"
	"aphel/payload"
	"aphel/tenant"
)

const (
	EffectJob = "plugin.effect"

	codeEffectKey   = "plugin_effect_key_conflict"
	codeEffectLimit = "plugin_effect_limit"
	longestEffect   = 128
	largestCommand  = 64 << 10
	mostEffects     = 100
)

type effect = store.Effect

func keyConflict() error {
	return fault.New(fault.Conflict, codeEffectKey, "the effect key was already used with another command")
}

func (c *call) deferEffect(ctx context.Context, key, written string) (string, error) {
	if c.readOnly {
		return "", fault.New(fault.Forbidden, codeReadOnly, "this plugin execution cannot defer side effects")
	}
	if key == "" || len(key) > longestEffect || len(written) > largestCommand || len(c.effects) >= mostEffects {
		return "", fault.New(fault.Validation, codeEffectInvalid, "effect keys must have 1 to 128 bytes; commands are limited to 64 KiB and 100 per hook")
	}
	wanted, err := readCommand([]byte(written))
	if err != nil {
		return "", err
	}
	if err := wanted.check(ctx, c.plugin); err != nil {
		return "", err
	}
	execution := change.From(ctx).Execution
	if execution == nil {
		return "", fault.New(fault.Internal, "", "plugin execution context is missing")
	}
	content, err := payload.Encode(wanted)
	if err != nil {
		return "", err
	}
	for _, known := range c.effects {
		if known.Key == key {
			if !same(known.Command, content) {
				return "", keyConflict()
			}
			return known.ID, nil
		}
	}
	captured, err := authority.Capture(ctx)
	if err != nil {
		return "", err
	}
	pending := &effect{
		ID: clock.NewID(), Plugin: c.plugin.Key, ExecutionID: execution.ID, Key: key, Command: content, Authority: captured, Execution: execution,
	}
	if c.inHook {
		c.effects = append(c.effects, pending)
		return pending.ID, nil
	}
	return keepNow(ctx, pending)
}

func keepNow(ctx context.Context, pending *effect) (id string, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	err = db.Transaction(database.Detached(ctx), func(ctx context.Context, tx *database.Tx) error {
		kept, err := keepEffects(ctx, tx, []*effect{pending})
		if err == nil {
			id = kept[0]
		}
		return err
	})
	return id, err
}

func same(left, right json.RawMessage) bool {
	var one, other any
	return payload.Decode(left, &one) == nil && payload.Decode(right, &other) == nil && reflect.DeepEqual(one, other)
}

func keepEffects(ctx context.Context, tx *database.Tx, pending []*effect) ([]string, error) {
	kept := make([]string, 0, len(pending))
	for _, wanted := range pending {
		id, err := keepEffect(ctx, tx, wanted)
		if err != nil {
			return nil, err
		}
		kept = append(kept, id)
	}
	return kept, nil
}

func keepEffect(ctx context.Context, tx *database.Tx, wanted *effect) (string, error) {
	count, err := store.LockedEffectCount(ctx, tx, wanted.Plugin, wanted.ExecutionID)
	if err != nil {
		return "", err
	}
	inserted, err := store.InsertEffect(ctx, tx, wanted)
	if err != nil {
		return "", err
	}
	if inserted {
		if count >= mostEffects {
			return "", fault.New(fault.Validation, codeEffectLimit, "an execution can defer at most 100 distinct effects")
		}
		if err := store.CountEffect(ctx, tx, wanted.Plugin, wanted.ExecutionID); err != nil {
			return "", err
		}
	}
	known, err := store.LockEffect(ctx, tx, wanted.Plugin, wanted.ExecutionID, wanted.Key)
	if err != nil {
		return "", err
	}
	if !same(known.Command, wanted.Command) {
		return "", keyConflict()
	}
	_, err = jobs.Enqueue(ctx, tx, jobs.Job{Kind: EffectJob, Payload: map[string]string{"id": known.ID}, UniqueKey: EffectJob + ":" + known.ID})
	return known.ID, err
}

func (c *call) effectResult(ctx context.Context, id string) (*string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := store.EffectResult(ctx, db, c.plugin.Key, id)
	if err != nil || found == nil {
		return nil, err
	}
	written := string(found)
	return &written, nil
}

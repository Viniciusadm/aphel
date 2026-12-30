package guest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"aphel/access"
	"aphel/authority"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/store"
	"aphel/payload"
	"aphel/tenant"
)

const (
	codeOperationUnknown    = "plugin_operation_unknown"
	codeOperationUndeclared = "plugin_operation_not_declared"
	codeOperationTimeout    = "plugin_operation_timeout"
	codeQueryAuthority      = "plugin_query_authority_changed"
	codeQueryUnknown        = "plugin_query_outcome_unknown"
)

func operation(ctx context.Context, key string) (*module.OperationEntry, error) {
	return module.FindOperation(ctx, key)
}

func writes(found *module.OperationEntry) bool { return found.Spec.Effect != module.Reads }

func optionalInput(written string) (json.RawMessage, error) {
	if strings.TrimSpace(written) == "" {
		return json.RawMessage("{}"), nil
	}
	return value(written)
}

func (c *call) invoke(ctx context.Context, key, written string) (string, error) {
	found, err := operation(ctx, key)
	if err != nil {
		return "", err
	}
	if c.retryable && found != nil && found.Spec.Effect == module.Writes && !found.Spec.Idempotent {
		return "", effectRequired()
	}
	return invoke(ctx, c.plugin, found, key, written, c.inHook || c.readOnly)
}

func invoke(ctx context.Context, plugin *catalog.Plugin, found *module.OperationEntry, key, written string, inHook bool) (string, error) {
	if !plugin.Manifest.UsesOperation(key) {
		return "", fault.Newf(fault.Forbidden, codeOperationUndeclared, "the plugin does not declare the operation %s in `operations`", key)
	}
	if found == nil {
		return "", fault.Newf(fault.NotFound, codeOperationUnknown, "the operation %s does not exist or its module is disabled", key)
	}
	if writes(found) && inHook {
		return "", fault.New(fault.Conflict, codeWriteInHook, "plugins cannot call writing operations inside a hook; do it when the matching event arrives")
	}
	input, err := optionalInput(written)
	if err != nil {
		return "", err
	}
	if found.Spec.Effect == module.External && !found.Spec.Idempotent {
		return externalQuery(ctx, plugin.Key, found, input)
	}
	output, err := found.Invoke(ctx, input)
	if err != nil {
		return "", late(ctx, err, "the operation "+key+" did not finish within the plugin call time", codeOperationTimeout)
	}
	return encoded(output)
}

func late(ctx context.Context, err error, message, code string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fault.New(fault.Unavailable, code, message)
	}
	return err
}

func authorityHash(ctx context.Context) (string, error) {
	captured, err := authority.Capture(ctx)
	if err != nil {
		return "", err
	}
	captured.Execution = nil
	written, err := payload.Encode(captured)
	return bundle.Checksum(written), err
}

func externalQuery(ctx context.Context, plugin string, found *module.OperationEntry, input json.RawMessage) (string, error) {
	execution := change.From(ctx).Execution
	if execution == nil {
		return "", fault.New(fault.Internal, "", "external plugin queries require an execution context")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	hash, err := authorityHash(ctx)
	if err != nil {
		return "", err
	}
	query := &store.Query{Plugin: plugin, ExecutionID: execution.ID, Operation: found.Key, InputHash: bundle.Checksum(input)}
	started, err := query.Start(ctx, db, hash)
	if err != nil {
		return "", err
	}
	if !started {
		return answeredQuery(ctx, db, query, hash)
	}
	output, err := found.Invoke(ctx, input)
	settling := context.WithoutCancel(ctx)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", late(ctx, err, "the external query exceeded the plugin call time", codeOperationTimeout)
	}
	if err != nil {
		return "", errors.Join(err, query.Fail(settling, db))
	}
	if err := query.Complete(settling, db, output); err != nil {
		return "", err
	}
	return encoded(output)
}

func answeredQuery(ctx context.Context, db database.Querier, query *store.Query, hash string) (string, error) {
	known, err := query.Find(ctx, db)
	switch {
	case err != nil:
		return "", err
	case known.Authority != hash:
		return "", fault.New(fault.Forbidden, codeQueryAuthority, "the authority of the cached external query has changed")
	case known.Status != store.Completed:
		return "", fault.New(fault.Conflict, codeQueryUnknown,
			"the external query already started and has no completed result; it will not be called again automatically")
	case known.Output == nil:
		return "null", nil
	}
	return string(known.Output), nil
}

func ProvidedOperations(plugin *catalog.Plugin) []*module.OperationEntry {
	declared := plugin.Manifest.Provides.Operations
	provided := make([]*module.OperationEntry, len(declared))
	for index := range declared {
		known := &declared[index]
		effect := module.Effect(known.Effect)
		spec := module.Spec{
			Description: known.Description, Effect: effect, Idempotent: known.Idempotent,
			Durable: known.Idempotent && effect != module.Reads, AI: known.AI, Input: known.Input, Output: known.Output,
		}
		if known.Permission != nil {
			spec.Permission = access.Permission(*known.Permission)
		}
		provided[index] = &module.OperationEntry{Key: known.Key, Spec: spec, Invoke: func(ctx context.Context, input json.RawMessage) (any, error) {
			return OnOperation(ctx, plugin, known.Key, input)
		}}
	}
	return provided
}

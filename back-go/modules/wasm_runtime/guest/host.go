package guest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"aphel/fault"
)

const (
	codeReadOnly       = "plugin_read_only"
	codeWriteInHook    = "plugin_write_in_hook"
	codeEffectRequired = "plugin_effect_required"
	codeProtocol       = "plugin_protocol_error"
	codeRecordNotFound = "record_not_found"
)

type function func(c *call, ctx context.Context, arguments []json.RawMessage) (any, error)

func argument[T any](arguments []json.RawMessage, index int, target *T) error {
	if index >= len(arguments) {
		return fault.Newf(fault.Validation, codeProtocol, "argument %d is missing", index+1)
	}
	if err := json.Unmarshal(arguments[index], target); err != nil {
		return fault.Newf(fault.Validation, codeProtocol, "argument %d is invalid: %s", index+1, err)
	}
	return nil
}

func with0[O any](run func(*call, context.Context) (O, error)) function {
	return func(c *call, ctx context.Context, _ []json.RawMessage) (any, error) { return run(c, ctx) }
}

func with1[A, O any](run func(*call, context.Context, A) (O, error)) function {
	return func(c *call, ctx context.Context, arguments []json.RawMessage) (any, error) {
		var first A
		if err := argument(arguments, 0, &first); err != nil {
			return nil, err
		}
		return run(c, ctx, first)
	}
}

func with2[A, B, O any](run func(*call, context.Context, A, B) (O, error)) function {
	return func(c *call, ctx context.Context, arguments []json.RawMessage) (any, error) {
		var second B
		if err := argument(arguments, 1, &second); err != nil {
			return nil, err
		}
		return with1(func(c *call, ctx context.Context, first A) (O, error) { return run(c, ctx, first, second) })(c, ctx, arguments)
	}
}

func with3[A, B, C, O any](run func(*call, context.Context, A, B, C) (O, error)) function {
	return func(c *call, ctx context.Context, arguments []json.RawMessage) (any, error) {
		var third C
		if err := argument(arguments, 2, &third); err != nil {
			return nil, err
		}
		return with2(func(c *call, ctx context.Context, first A, second B) (O, error) {
			return run(c, ctx, first, second, third)
		})(c, ctx, arguments)
	}
}

func with4[A, B, C, D, O any](run func(*call, context.Context, A, B, C, D) (O, error)) function {
	return func(c *call, ctx context.Context, arguments []json.RawMessage) (any, error) {
		var fourth D
		if err := argument(arguments, 3, &fourth); err != nil {
			return nil, err
		}
		return with3(func(c *call, ctx context.Context, first A, second B, third C) (O, error) {
			return run(c, ctx, first, second, third, fourth)
		})(c, ctx, arguments)
	}
}

func direct(run function) function {
	return func(c *call, ctx context.Context, arguments []json.RawMessage) (any, error) {
		if err := c.direct(); err != nil {
			return nil, err
		}
		return run(c, ctx, arguments)
	}
}

func writing(run function) function {
	return func(c *call, ctx context.Context, arguments []json.RawMessage) (any, error) {
		if err := c.writable(); err != nil {
			return nil, err
		}
		return run(c, ctx, arguments)
	}
}

var functions map[string]function

func init() {
	functions = map[string]function{
		"get-record":        with2((*call).getRecord),
		"list-records":      with2((*call).listRecords),
		"aggregate-records": with1((*call).aggregateRecords),
		"iterate-records":   with3((*call).iterateRecords),
		"create-record":     writing(with2((*call).createRecord)),
		"update-record":     direct(with3((*call).updateRecord)),
		"delete-record":     direct(with2((*call).deleteRecord)),
		"update-record-if":  writing(with4((*call).updateRecordIf)),
		"apply-records":     writing(with1((*call).applyRecords)),

		"set-audit-reason": with1((*call).setAuditReason),
		"upload-file":      direct(with4((*call).uploadFile)),
		"read-file":        with1((*call).readFile),
		"list-files":       with2((*call).listFiles),
		"detach-file":      direct(with3((*call).detachFile)),
		"respond-bytes":    with3((*call).respondBytes),

		"can":         with1((*call).can),
		"permissions": with0(func(_ *call, ctx context.Context) ([]string, error) { return effective(ctx) }),

		"kv-get":           with2((*call).kvGet),
		"kv-set":           direct(with3((*call).kvSet)),
		"kv-delete":        direct(with2((*call).kvDelete)),
		"kv-list":          with1((*call).kvList),
		"kv-increment":     direct(with3((*call).kvIncrement)),
		"kv-set-if-absent": direct(with3((*call).kvSetIfAbsent)),
		"next-number":      direct(with1((*call).nextNumber)),

		"sign-bytes":       with3((*call).signBytes),
		"effect-result":    with1((*call).effectResult),
		"http-fetch":       direct(with1((*call).httpFetch)),
		"send-certificate": direct(with4((*call).sendCertificate)),

		"notify": direct(with1((*call).notify)),
		"emit":   direct(with4((*call).emit)),

		"invoke":             with2((*call).invoke),
		"contract-available": with1((*call).contractAvailable),
		"define-field":       writing(with2((*call).defineField)),
		"run-hook":           with4((*call).runHook),
		"contributions":      with1((*call).contributions),
		"call-contribution":  with4((*call).callContribution),

		"defer-effect":           with2((*call).deferEffect),
		"hook-state-json":        with0((*call).hookState),
		"execution-context-json": with0((*call).executionContext),

		"settings-json":     with0((*call).settings),
		"organization-json": with0((*call).organization),
		"list-users":        with1((*call).listUsers),
		"list-roles":        with0((*call).listRoles),
		"list-teams":        with0((*call).listTeams),
		"secret":            with1((*call).secret),
		"now":               with0((*call).now),
		"log":               with2((*call).log),
	}
}

func (c *call) Call(ctx context.Context, name string, written json.RawMessage) (any, error) {
	run, known := functions[name]
	if !known {
		return nil, answered(codeProtocol, fmt.Sprintf("unknown host function %s", name), 422)
	}
	var arguments []json.RawMessage
	if err := json.Unmarshal(written, &arguments); err != nil && strings.TrimSpace(string(written)) != "null" {
		return nil, answered(codeProtocol, err.Error(), 422)
	}
	output, err := run(c, ctx, arguments)
	if err != nil {
		return nil, c.answer(ctx, err)
	}
	return output, nil
}

type nothing struct{}

func (nothing) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

func (c *call) writable() error {
	switch {
	case c.readOnly:
		return fault.New(fault.Forbidden, codeReadOnly, "this plugin execution cannot produce side effects")
	case c.inHook:
		return fault.New(fault.Conflict, codeWriteInHook, "plugins cannot execute side effects inside a record hook; use a durable event handler")
	}
	return nil
}

func (c *call) direct() error {
	if err := c.writable(); err != nil {
		return err
	}
	if c.retryable {
		return effectRequired()
	}
	return nil
}

func effectRequired() error {
	return fault.New(fault.Conflict, codeEffectRequired, "retryable plugin handlers write directly only retry-safe changes "+
		"(conditional updates, creates of the plugin's own entities carrying a unique key, idempotent operations); use defer-effect for the rest")
}

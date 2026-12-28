package guest

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/modules/wasm_runtime/catalog"
)

const (
	hookTime     = 2 * time.Second
	widgetTime   = 5 * time.Second
	routeTime    = 10 * time.Second
	usualTime    = 30 * time.Second
	scheduleTime = 60 * time.Second
)

type RawBody struct {
	ContentType string
	Name        string
	Content     []byte
}

type call struct {
	plugin    *catalog.Plugin
	inHook    bool
	readOnly  bool
	retryable bool
	route     bool
	state     json.RawMessage
	reason    *string
	effects   []*effect
	raw       *RawBody
}

func sortedKeys(keys []string) []string {
	slices.Sort(keys)
	return slices.Compact(keys)
}

func (c *call) run(ctx context.Context, limit time.Duration, export string, result any, arguments ...any) error {
	backend, err := c.plugin.Backend(ctx)
	if err != nil {
		return err
	}
	return c.refused(ctx, backend.Call(ctx, c, limit, export, arguments, result))
}

func (c *call) started(ctx context.Context, trigger string, nested bool, scope *access.Scope) (context.Context, error) {
	var parent *change.Execution
	if nested {
		parent = change.From(ctx).Execution
	}
	execution, err := change.PluginExecution(parent, c.plugin.Key, trigger, scope)
	if err != nil {
		return nil, err
	}
	return execution.Within(ctx), nil
}

func (c *call) asCaller(ctx context.Context, trigger string, nested bool) (context.Context, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if ctx, err = c.started(ctx, trigger, nested, scope); err != nil {
		return nil, err
	}
	if scope, err = narrowed(ctx, c.plugin, scope); err != nil {
		return nil, err
	}
	return access.With(ctx, scope), nil
}

func (c *call) asInstaller(ctx context.Context) (context.Context, error) {
	scope, err := installerScope(ctx, c.plugin)
	if err != nil {
		return nil, err
	}
	return access.With(ctx, scope), nil
}

func OnEvent(ctx context.Context, plugin *catalog.Plugin, event *Event) error {
	started := &call{plugin: plugin, retryable: true}
	ctx, err := started.asInstaller(ctx)
	if err != nil {
		return err
	}
	return started.run(ctx, usualTime, "on-event", nil, event)
}

func OnContinuation(ctx context.Context, plugin *catalog.Plugin, event *Event) error {
	return (&call{plugin: plugin, retryable: true}).run(ctx, usualTime, "on-event", nil, event)
}

func OnSchedule(ctx context.Context, plugin *catalog.Plugin, name, slot string) error {
	started := &call{plugin: plugin, retryable: true}
	ctx, err := started.asInstaller(ctx)
	if err != nil {
		return err
	}
	return started.run(ctx, scheduleTime, "on-schedule", nil, name, slot)
}

func OnWidget(ctx context.Context, plugin *catalog.Plugin, name string, request *WidgetRequest) (json.RawMessage, error) {
	started := &call{plugin: plugin, readOnly: true}
	ctx, err := started.asCaller(ctx, "widget", false)
	if err != nil {
		return nil, err
	}
	var output string
	err = started.run(ctx, widgetTime, "on-widget", &output, name, request)
	return parsed(output), err
}

func parsed(written string) json.RawMessage {
	if !json.Valid([]byte(written)) {
		return json.RawMessage("null")
	}
	return json.RawMessage(written)
}

func OnRoute(ctx context.Context, plugin *catalog.Plugin, request *Request) (*Response, *RawBody, error) {
	started := &call{plugin: plugin, route: true}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	if ctx, err = started.started(ctx, "route", false, scope); err != nil {
		return nil, nil, err
	}
	request.Params, request.Query, request.Headers = filled(request.Params), filled(request.Query), filled(request.Headers)
	request.Raw = append([]byte{}, request.Raw...)
	var response Response
	err = started.run(ctx, routeTime, "on-route", &response, request)
	return &response, started.raw, err
}

func filled[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

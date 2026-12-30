package guest

import (
	"context"
	"encoding/json"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/fault"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
	"aphel/payload"
	"aphel/tenant"
)

const codeContributionUnknown = "plugin_contribution_unknown"

func OnAction(ctx context.Context, plugin *catalog.Plugin, step string, wanted *ActionCall) (json.RawMessage, error) {
	started := &call{plugin: plugin, retryable: true}
	ctx, err := started.asCaller(ctx, "automation", true)
	if err != nil {
		return nil, err
	}
	execution := change.From(ctx).Execution
	execution.Automation = &change.Automation{AutomationID: wanted.AutomationID, RunID: wanted.RunID, StepID: step}
	source := "automation:" + bundle.Checksum([]byte(wanted.AutomationID+":"+wanted.RunID+":"+step))
	if execution, err = recordedOnce(ctx, plugin.Key, source, execution); err != nil {
		return nil, err
	}
	var output string
	err = started.run(execution.Within(ctx), usualTime, "on-action", &output, wanted)
	return parsed(output), err
}

func recordedOnce(ctx context.Context, plugin, source string, execution *change.Execution) (*change.Execution, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := store.RecordExecution(ctx, db, &store.Execution{ID: execution.ID, Plugin: plugin, Source: source, Execution: execution}); err != nil {
		return nil, err
	}
	known, err := store.ExecutionOf(ctx, db, plugin, source)
	if err != nil {
		return nil, err
	}
	return known.Execution, nil
}

func OnDataSubject(ctx context.Context, plugin *catalog.Plugin, id, action string, input any) (json.RawMessage, error) {
	started := &call{plugin: plugin, retryable: true}
	ctx, err := started.asInstaller(ctx)
	if err != nil {
		return nil, err
	}
	if ctx, err = started.started(ctx, "privacy", false, nil); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	written, err := payload.Encode(input)
	if err != nil {
		return nil, err
	}
	var output string
	err = started.run(ctx, scheduleTime, "on-action", &output, &ActionCall{
		Name: "privacy." + action, Input: string(written), RecordType: "privacy_request", RecordID: id, Record: "{}", RunID: id, Actor: ActorIn(scope),
	})
	return checked(output, err, "the plugin "+plugin.Key+" answered a data subject call with invalid JSON")
}

func checked(output string, err error, problem string) (json.RawMessage, error) {
	if err == nil && !json.Valid([]byte(output)) {
		err = fault.New(fault.Internal, "", problem)
	}
	return json.RawMessage(output), err
}

func withOrigin(ctx context.Context) (context.Context, *access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	origin := scope.Origin()
	return access.With(ctx, origin), origin, nil
}

func OnOperation(ctx context.Context, plugin *catalog.Plugin, key string, input json.RawMessage) (json.RawMessage, error) {
	declared := plugin.Manifest.ProvidedOperation(key)
	ctx, origin, err := withOrigin(ctx)
	if err != nil {
		return nil, err
	}
	if declared.Permission != nil {
		if err := origin.Require(access.Permission(*declared.Permission)); err != nil {
			return nil, err
		}
	}
	started := &call{plugin: plugin, readOnly: declared.Effect == manifest.Read}
	if ctx, err = started.asCaller(ctx, "operation", true); err != nil {
		return nil, err
	}
	var output string
	err = started.run(ctx, usualTime, "on-operation", &output, key, string(input))
	return checked(output, err, "the plugin "+plugin.Key+" answered operation "+key+" with invalid JSON")
}

func OnContribution(ctx context.Context, plugin *catalog.Plugin, point, name string, input json.RawMessage) (json.RawMessage, error) {
	contributed := plugin.Manifest.Contribute
	at := slices.IndexFunc(contributed, func(known manifest.Contribution) bool { return known.Point == point && known.Name == name })
	if at < 0 {
		return nil, fault.Newf(fault.NotFound, codeContributionUnknown, "plugin %s does not contribute %s to %s", plugin.Key, name, point)
	}
	started := &call{plugin: plugin}
	ctx, err := started.asCaller(ctx, "contribution", true)
	if err != nil {
		return nil, err
	}
	var output string
	err = started.run(ctx, contributed[at].Limit(), "on-contribution", &output, point, name, string(input))
	return checked(output, err, "the plugin "+plugin.Key+" answered contribution "+name+" with invalid JSON")
}

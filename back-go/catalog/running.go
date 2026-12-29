package catalog

import (
	"context"
	"slices"
	"strings"

	"aphel/contracts/notifications"
	"aphel/module"
)

const pluginRuntime = "wasm_runtime"

func (d *Document) extend(ctx context.Context, state *module.State) error {
	events, err := module.PublicEvents(ctx)
	if err != nil {
		return err
	}
	d.Events = slices.Clone(d.Events)
	for _, known := range events {
		if !slices.ContainsFunc(d.Events, func(listed Event) bool { return listed.Type == known.Type }) {
			d.Events = append(d.Events, Event{known.Type, known.Resource.Key, known.Description})
		}
	}
	slices.SortFunc(d.Events, func(left, right Event) int { return strings.Compare(left.Type, right.Type) })
	operations, err := module.Extensions[*module.OperationEntry](ctx)
	if err != nil {
		return err
	}
	for _, known := range operations {
		if !slices.ContainsFunc(d.Operations, func(listed Operation) bool { return listed.Key == known.Key }) {
			d.Operations = append(d.Operations, running(known))
		}
	}
	slices.SortFunc(d.Operations, func(left, right Operation) int { return strings.Compare(left.Key, right.Key) })
	return d.keepKinds(ctx, state)
}

func (d *Document) keepKinds(ctx context.Context, state *module.State) error {
	described := d.NotificationKinds
	d.NotificationKinds = nil
	if !state.Enabled("notifications") {
		return nil
	}
	kinds, err := notifications.Kinds(ctx)
	if err != nil {
		return err
	}
	for _, listed := range described {
		if slices.ContainsFunc(kinds, func(known notifications.Definition) bool { return known.Kind == listed.Kind }) {
			d.NotificationKinds = append(d.NotificationKinds, listed)
		}
	}
	for _, known := range kinds {
		if !slices.ContainsFunc(described, func(listed NotificationKind) bool { return listed.Kind == known.Kind }) {
			d.NotificationKinds = append(d.NotificationKinds, NotificationKind{known.Kind, known.EmailByDefault, known.PushByDefault})
		}
	}
	return nil
}

func running(known *module.OperationEntry) Operation {
	described := Operation{
		Key: known.Key, Module: pluginRuntime, Description: known.Spec.Description, Effect: string(known.Spec.Effect), Idempotent: known.Spec.Idempotent,
		Durable: known.Spec.Durable, Automation: known.Spec.Automation != nil, Bulk: known.Spec.Bulk, AI: known.Spec.AI, Enabled: true,
	}
	if permission := string(known.Spec.Permission); permission != "" {
		described.Permission = &permission
	}
	return described
}

package wasm_runtime

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"aphel/feed"
	"aphel/httpapi"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/setup"
)

type hookView struct {
	Key         string `json:"key"`
	Module      string `json:"module"`
	RecordType  string `json:"record_type"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

type operationView struct {
	Key           string `json:"key"`
	Module        string `json:"module"`
	Description   string `json:"description"`
	Writes        bool   `json:"writes"`
	Durable       bool   `json:"durable"`
	ExternalQuery bool   `json:"external_query"`
	Enabled       bool   `json:"enabled"`
}

type pointView struct {
	Key         string `json:"key"`
	Plugin      string `json:"plugin"`
	Description string `json:"description"`
	Backend     bool   `json:"backend"`
	Data        any    `json:"data_schema"`
	Input       any    `json:"input_schema"`
	Output      any    `json:"output_schema"`
}

type slotView struct {
	Key         string `json:"key"`
	Plugin      string `json:"plugin"`
	Description string `json:"description"`
}

type hostView struct {
	Hooks      []hookView      `json:"hooks"`
	Operations []operationView `json:"operations"`
	Points     []pointView     `json:"points"`
	Slots      []slotView      `json:"slots"`
}

func recordHookKind(key string) module.HookKind {
	switch key {
	case manifest.Saving:
		return module.Filter
	case manifest.Validating, manifest.Deleting, manifest.Archiving:
		return module.Veto
	}
	return module.Action
}

func hostCatalog(ctx context.Context) (*hostView, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	view := &hostView{Hooks: []hookView{}, Operations: []operationView{}, Points: []pointView{}, Slots: []slotView{}}
	for _, key := range manifest.RecordHooks {
		view.Hooks = append(view.Hooks, hookView{key, Key, manifest.Everything, string(recordHookKind(key)), "Generic record pipeline hook", true})
	}
	for _, declared := range app.Modules() {
		enabled := state.Enabled(declared.Key)
		for _, extension := range declared.Extensions {
			switch known := extension.(type) {
			case module.PluginHook:
				view.Hooks = append(view.Hooks, hookView{known.Key, declared.Key, known.RecordType, string(known.Kind), known.Description, enabled})
			case *module.OperationEntry:
				view.Operations = append(view.Operations, describeOperation(known, declared.Key, enabled))
			}
		}
	}
	running, err := module.Extensions[*module.OperationEntry](ctx)
	if err != nil {
		return nil, err
	}
	for _, known := range running {
		if !slices.ContainsFunc(view.Operations, func(listed operationView) bool { return listed.Key == known.Key }) {
			view.Operations = append(view.Operations, describeOperation(known, Key, true))
		}
	}
	slices.SortFunc(view.Operations, func(left, right operationView) int { return cmp.Compare(left.Key, right.Key) })
	for _, plugin := range current.Plugins {
		view.add(plugin.Manifest)
	}
	return view, nil
}

func describeOperation(known *module.OperationEntry, owner string, enabled bool) operationView {
	return operationView{
		known.Key, owner, known.Spec.Description, known.Spec.Effect != module.Reads, known.Spec.Durable, known.Spec.Effect == module.External, enabled,
	}
}

func declaredSchema(schema manifest.Schema) any {
	if schema == nil {
		return nil
	}
	return schema
}

func (v *hostView) add(plugin *manifest.Manifest) {
	for _, hook := range plugin.Hooks.Declare {
		v.Hooks = append(v.Hooks, hookView{hook.Key, plugin.Key, hook.RecordType, hook.Kind, hook.Description, true})
	}
	for _, point := range plugin.Points {
		v.Points = append(v.Points, pointView{point.Key, plugin.Key, point.Description, point.Backend, declaredSchema(point.Data), declaredSchema(point.Input), declaredSchema(point.Output)})
	}
	for _, slot := range plugin.Slots {
		v.Slots = append(v.Slots, slotView{slot.Key, plugin.Key, slot.Description})
	}
}

type changesQuery struct {
	Since uint64  `query:"since,default"`
	Limit *uint32 `query:"limit"`
}

func followed(ctx context.Context, key string) (feed.Filter, error) {
	plugin, err := setup.Installed(ctx, key)
	if err != nil {
		return feed.Filter{}, err
	}
	if !plugin.Enabled {
		return feed.Filter{}, setup.NotFound(key)
	}
	return feed.Filter{RecordTypes: plugin.Manifest.RecordTypes(), Events: []string{manifest.EventPrefix + key + "."}}, nil
}

func listChanges(w http.ResponseWriter, r *http.Request) error {
	query, err := httpapi.Query[changesQuery](r)
	if err != nil {
		return err
	}
	filter, err := followed(r.Context(), r.PathValue("key"))
	if err != nil {
		return err
	}
	limit := feed.LargestPage
	if query.Limit != nil {
		limit = int(min(max(*query.Limit, 1), feed.LargestPage))
	}
	page, err := feed.Page(r.Context(), filter, query.Since, limit)
	if err != nil {
		return err
	}
	return httpapi.JSON(w, http.StatusOK, page)
}

func streamChanges(w http.ResponseWriter, r *http.Request) error {
	query, err := httpapi.Query[changesQuery](r)
	if err != nil {
		return err
	}
	filter, err := followed(r.Context(), r.PathValue("key"))
	if err != nil {
		return err
	}
	since := query.Since
	if resumed, known := feed.Resumed(r); known {
		since = resumed
	}
	return feed.Stream(w, r, filter, since)
}

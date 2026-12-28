package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"aphel/access"
	"aphel/contracts/provisioning"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/pack"
	"aphel/modules/wasm_runtime/store"
	"aphel/payload"
	"aphel/tenant"
)

const (
	codeProvisionerUnknown = "plugin_pack_provisioner_unknown"
	codeProvisionReference = "plugin_pack_provision_reference"

	failed  = "failed"
	skipped = "skipped"
)

type Problem struct {
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Fields  []string `json:"fields"`
}

func ProblemOf(err error) *Problem {
	known := fault.From(err)
	problem := &Problem{Code: "internal_error", Message: known.Public(), Fields: []string{}}
	switch {
	case known.Code != "":
		problem.Code = known.Code
	case known.Kind == fault.Conflict:
		problem.Code = "conflict"
	case known.Kind == fault.NotFound:
		problem.Code = "not_found"
	case known.Kind == fault.Validation:
		problem.Code = "validation_error"
	}
	for _, field := range known.Fields {
		problem.Fields = append(problem.Fields, field.Field+": "+field.Message)
	}
	return problem
}

type ProvisionPlan struct {
	Key    string   `json:"key"`
	Kind   string   `json:"kind"`
	Action string   `json:"action"`
	Error  *Problem `json:"error"`
}

type ProvisionResult struct {
	Key        string   `json:"key"`
	Kind       string   `json:"kind"`
	Status     string   `json:"status"`
	ResourceID *string  `json:"resource_id"`
	Error      *Problem `json:"error"`
}

func dataHash(resource *pack.Resource) (string, error) {
	written, err := payload.Encode(map[string]any{
		"kind": resource.Kind, "target": resource.Target, "mode": resource.Mode, "data": resource.Data, "unique": resource.Unique,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(written)
	return hex.EncodeToString(sum[:]), nil
}

func noProvisioner(kind string) error {
	return fault.New(fault.Validation, codeProvisionerUnknown, "no enabled module provides "+kind)
}

func provisionable(app *module.App, state *module.State, pending []string, kind string) bool {
	return slices.ContainsFunc(app.Modules(), func(declared module.Module) bool {
		return (state.Enabled(declared.Key) || slices.Contains(pending, declared.Key)) &&
			slices.ContainsFunc(declared.Extensions, func(extension any) bool {
				known, provisions := extension.(*provisioning.Provisioner)
				return provisions && known.Kind == kind
			})
	})
}

func applied(known map[string]store.Resource, key string) *store.Resource {
	found, present := known[key]
	if !present || found.Status == failed || found.Status == skipped {
		return nil
	}
	return &found
}

func PlanProvisions(ctx context.Context, declared *pack.Manifest, pending []string) ([]ProvisionPlan, error) {
	plans := []ProvisionPlan{}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := store.PackResources(ctx, db, declared.Key)
	if err != nil {
		return nil, err
	}
	order, _ := declared.Order()
	for _, resource := range order {
		plan := ProvisionPlan{Key: resource.Key, Kind: resource.Kind, Action: "create"}
		if !provisionable(app, state, pending, resource.Kind) {
			plan.Error = ProblemOf(noProvisioner(resource.Kind))
		}
		if known := applied(existing, resource.Key); known != nil {
			hash, err := dataHash(resource)
			if err != nil {
				return nil, err
			}
			switch {
			case resource.Mode == provisioning.Seed:
				plan.Action = "keep"
			case known.DataHash == hash:
				plan.Action = "unchanged"
			default:
				plan.Action = "reconcile"
			}
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

type provisioningRun struct {
	db        *database.DB
	declared  *pack.Manifest
	existing  map[string]store.Resource
	applied   map[string]map[string]any
	installer map[string]string
	unusable  map[string]bool
	failed    bool
}

func RunProvisions(ctx context.Context, declared *pack.Manifest) (results []ProvisionResult, failed bool, err error) {
	order, problems := declared.Order()
	if len(problems) > 0 {
		return nil, false, &fault.Error{Kind: fault.Validation, Code: pack.CodeInvalid, Message: "invalid pack resources", Fields: problems}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, false, err
	}
	run := &provisioningRun{db: db, declared: declared, applied: map[string]map[string]any{}, unusable: map[string]bool{}}
	if run.existing, err = store.PackResources(ctx, db, declared.Key); err != nil {
		return nil, false, err
	}
	for key := range run.existing {
		if known := applied(run.existing, key); known != nil {
			run.applied[key], _ = known.Applied.(map[string]any)
		}
	}
	if run.installer, err = installerOf(ctx, db); err != nil {
		return nil, false, err
	}
	results = []ProvisionResult{}
	for _, resource := range order {
		result, err := run.resource(ctx, resource)
		if err != nil {
			return nil, false, err
		}
		results = append(results, *result)
	}
	return results, run.failed, nil
}

func installerOf(ctx context.Context, q database.Querier) (map[string]string, error) {
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() {
		return nil, err
	}
	found, err := store.Users(ctx, q, &store.UserQuery{IDs: []string{scope.UserID}})
	if err != nil || len(found.Data) == 0 {
		return nil, err
	}
	return map[string]string{"id": scope.UserID, "name": found.Data[0].Name}, nil
}

func (r *provisioningRun) resource(ctx context.Context, resource *pack.Resource) (*ProvisionResult, error) {
	result := &ProvisionResult{Key: resource.Key, Kind: resource.Kind, Status: skipped}
	if slices.ContainsFunc(resource.DependsOn, func(needed string) bool { return r.unusable[needed] }) {
		r.unusable[resource.Key] = true
		return result, nil
	}
	hash, err := dataHash(resource)
	if err != nil {
		return nil, err
	}
	known := applied(r.existing, resource.Key)
	if known != nil && (resource.Mode == provisioning.Seed || known.DataHash == hash) {
		result.Status, result.ResourceID = string(provisioning.Kept), known.ResourceID
		return result, nil
	}
	saved := &store.SavedResource{
		Pack: r.declared.Key, Key: resource.Key, Kind: resource.Kind, Target: resource.Target, Mode: string(resource.Mode), DataHash: hash,
	}
	outcome, err := r.provision(ctx, resource, known)
	if err != nil {
		r.failed, r.unusable[resource.Key] = true, true
		result.Status, result.Error = failed, ProblemOf(err)
		saved.Status, saved.Error = failed, result.Error
		return result, store.SavePackResource(ctx, r.db, saved)
	}
	result.Status, result.ResourceID = string(outcome.Action), &outcome.ID
	saved.Status, saved.ResourceID, saved.Applied = result.Status, &outcome.ID, outcome.Applied
	var values map[string]any
	if err := payload.Decode(outcome.Applied, &values); err == nil {
		r.applied[resource.Key] = values
	}
	return result, store.SavePackResource(ctx, r.db, saved)
}

func (r *provisioningRun) provision(ctx context.Context, resource *pack.Resource, known *store.Resource) (*provisioning.Outcome, error) {
	provisioner, err := provisioning.Find(ctx, resource.Kind)
	if err != nil {
		return nil, err
	}
	if provisioner == nil {
		return nil, noProvisioner(resource.Kind)
	}
	resolved, err := r.resolve(resource.Key, resource.Data)
	if err != nil {
		return nil, err
	}
	request := &provisioning.Request{Pack: r.declared.Key, Key: resource.Key, Mode: resource.Mode, Conflict: resource.Conflict}
	if request.Data, err = payload.Encode(resolved); err != nil {
		return nil, err
	}
	if resource.Target != nil {
		request.Target = *resource.Target
	}
	if resource.Unique != nil {
		request.Unique = *resource.Unique
	}
	if known != nil && known.ResourceID != nil {
		request.Existing = &provisioning.Existing{ID: *known.ResourceID}
		if request.Existing.Applied, err = payload.Encode(known.Applied); err != nil {
			return nil, err
		}
	}
	return provisioner.Apply(ctx, request)
}

func (r *provisioningRun) resolve(key string, value any) (any, error) {
	missing := func(name string) error {
		return fault.New(fault.Validation, codeProvisionReference, key+": "+name+" is not available")
	}
	switch written := value.(type) {
	case []any:
		resolved := make([]any, len(written))
		for index, item := range written {
			found, err := r.resolve(key, item)
			if err != nil {
				return nil, err
			}
			resolved[index] = found
		}
		return resolved, nil
	case map[string]any:
		if asked, installer := written["installer"]; installer && len(written) == 1 {
			field, _ := asked.(string)
			if found, known := r.installer[field]; known {
				return found, nil
			}
			return nil, missing("installer." + field)
		}
		if reference(written) {
			return r.referenced(written, missing)
		}
		resolved := make(map[string]any, len(written))
		for name, item := range written {
			found, err := r.resolve(key, item)
			if err != nil {
				return nil, err
			}
			resolved[name] = found
		}
		return resolved, nil
	}
	return value, nil
}

func reference(written map[string]any) bool {
	for name := range written {
		if name != "provision" && name != "field" && name != "prefix" {
			return false
		}
	}
	_, source := written["provision"]
	_, field := written["field"]
	return source && field
}

func (r *provisioningRun) referenced(written map[string]any, missing func(string) error) (any, error) {
	source, _ := written["provision"].(string)
	field, _ := written["field"].(string)
	found, known := r.applied[source][field]
	if !known {
		return nil, missing(source + "." + field)
	}
	prefix, prefixed := written["prefix"].(string)
	if text, ok := found.(string); ok && prefixed {
		return prefix + text, nil
	}
	return found, nil
}

func PluginSettings(ctx context.Context, request *provisioning.Request) (*provisioning.Outcome, error) {
	if request.Target == "" {
		return nil, pack.Invalid(request.Key + ": a plugin.settings resource needs target")
	}
	var wanted map[string]any
	if err := payload.Decode(request.Data, &wanted); err != nil {
		wanted = nil
	}
	plugin, err := Installed(ctx, request.Target)
	if err != nil {
		return nil, err
	}
	for _, name := range sortedNames(wanted) {
		if plugin.Manifest.Setting(name) == nil {
			return nil, fault.Newf(fault.Validation, "plugin_pack_setting_unknown", "%s: the plugin %s has no setting %s", request.Key, request.Target, name)
		}
	}
	changed, err := FillSettings(ctx, plugin, wanted)
	outcome := &provisioning.Outcome{Action: provisioning.Kept, ID: plugin.Key, Applied: json.RawMessage(request.Data)}
	if changed {
		outcome.Action = provisioning.Created
	}
	return outcome, err
}

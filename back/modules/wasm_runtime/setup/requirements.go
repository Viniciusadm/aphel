package setup

import (
	"context"
	"log/slog"

	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/modadmin"
	"aphel/module"
	"aphel/modules/wasm_runtime/pack"
	"aphel/organization"
	"aphel/payload"
	"aphel/version"
)

const (
	codeIncompatible         = "plugin_pack_aphel_incompatible"
	codeModuleMissing        = "plugin_pack_module_unavailable"
	codeConfigurationInvalid = "plugin_pack_configuration_invalid"
)

func Requirements(ctx context.Context, wanted *pack.Pack) ([]string, error) {
	declared := wanted.Manifest
	if declared.RequiresAphel != nil {
		requirement, valid := version.ParseRequirement(*declared.RequiresAphel)
		if !valid || !requirement.Accepts(version.Current) {
			return nil, fault.Newf(fault.Conflict, codeIncompatible,
				"the pack needs Aphel %s; this installation runs %s. Update Aphel before installing it", *declared.RequiresAphel, version.Current)
		}
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	needed := append([]string{}, declared.Modules...)
	for _, member := range wanted.Manifests() {
		if administrator := ObjectAdministration(app); len(member.Entities) > 0 && administrator != "" {
			needed = append(needed, administrator)
			break
		}
	}
	if len(declared.Configuration) > 0 {
		needed = append(needed, configuration.Key)
	}
	enabling := []string{}
	if len(needed) == 0 {
		return enabling, nil
	}
	views, err := modadmin.List(ctx)
	if err != nil {
		return nil, err
	}
	plan := &enableOrder{views: map[string]*modadmin.View{}, visited: map[string]bool{}, order: &enabling}
	for _, view := range views {
		plan.views[view.Key] = view
	}
	for _, key := range needed {
		if err := plan.add(key); err != nil {
			return nil, err
		}
	}
	return enabling, nil
}

type enableOrder struct {
	views   map[string]*modadmin.View
	visited map[string]bool
	order   *[]string
}

func (e *enableOrder) add(key string) error {
	if e.visited[key] {
		return nil
	}
	e.visited[key] = true
	view := e.views[key]
	if view == nil {
		return fault.Newf(fault.Conflict, codeModuleMissing,
			"the pack needs the module %s, which is not part of this Aphel build. Update Aphel before installing it", key)
	}
	if view.Enabled {
		return nil
	}
	for _, dependency := range view.Dependencies {
		if err := e.add(dependency.Key); err != nil {
			return err
		}
	}
	*e.order = append(*e.order, key)
	return nil
}

type ConfigurationPlan struct {
	Folder string `json:"folder"`
	Name   string `json:"name"`
}

type ConfigurationResult struct {
	Folder string   `json:"folder"`
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Error  *Problem `json:"error"`
}

func localeOf(ctx context.Context) (string, error) {
	profile, err := organization.Find(ctx)
	if err != nil || profile == nil {
		return "", err
	}
	return profile.Locale, nil
}

func PlanConfiguration(ctx context.Context, wanted *pack.Pack) ([]ConfigurationPlan, error) {
	plans := []ConfigurationPlan{}
	if len(wanted.Configuration) == 0 {
		return plans, nil
	}
	locale, err := localeOf(ctx)
	for _, known := range wanted.Configuration {
		plans = append(plans, ConfigurationPlan{known.Folder, known.Name(locale)})
	}
	return plans, err
}

func ApplyConfiguration(ctx context.Context, wanted *pack.Pack, skip bool) (results []ConfigurationResult, broken bool, err error) {
	results = []ConfigurationResult{}
	if len(wanted.Configuration) == 0 {
		return results, false, nil
	}
	locale, err := localeOf(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, known := range wanted.Configuration {
		result := ConfigurationResult{Folder: known.Folder, Name: known.Name(locale), Status: skipped}
		if !skip {
			result.Status = "applied"
			if err := configure(ctx, known.For(locale)); err != nil {
				slog.WarnContext(ctx, "pack configuration failed", "pack", wanted.Manifest.Key, "folder", known.Folder, "error", err)
				result.Status, result.Error, broken = failed, ProblemOf(err), true
			}
		}
		results = append(results, result)
	}
	return results, broken, nil
}

func configure(ctx context.Context, content any) error {
	packages, err := configuration.PackagesOf(ctx)
	if err != nil {
		return err
	}
	written, err := payload.Encode(content)
	if err != nil {
		return err
	}
	source := configuration.Source{Package: written}
	plan, err := packages.Plan(ctx, source)
	if err != nil {
		return err
	}
	if !plan.Valid {
		refused := &fault.Error{Kind: fault.Validation, Code: codeConfigurationInvalid, Message: "the configuration package of the pack is not valid here"}
		for _, issue := range plan.Issues {
			refused.Fields = append(refused.Fields, fault.Violation{Field: issue.Path, Message: issue.Message})
		}
		return refused
	}
	_, err = packages.Apply(ctx, configuration.ApplyRequest{Source: source, Fingerprint: plan.Fingerprint})
	return err
}

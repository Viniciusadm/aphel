package config_packages

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/payload"
)

const (
	statusAdded     = "added"
	statusChanged   = "changed"
	statusUnchanged = "unchanged"
	statusRemoved   = "removed"
)

type analysis struct {
	comparison *configuration.Comparison
	engine     *engine
	layouts    layouts
	whole      *configuration.Package
	parts      fragments
}

type installedState struct {
	version  *configuration.InstalledVersion
	sections map[string]any
	parts    fragments
	kept     map[string]bool
	changed  map[string]bool
	unknown  map[string]bool
}

func compareVersion(ctx context.Context, content any) (*configuration.Comparison, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	found, err := analyze(ctx, content)
	if err != nil {
		return nil, err
	}
	return found.comparison, nil
}

func (a *analysis) refuse(issues []configuration.Issue) (*analysis, error) {
	a.comparison.Issues = issues
	return a, nil
}

func analyze(ctx context.Context, content any) (*analysis, error) {
	engine, err := newEngine(ctx)
	if err != nil {
		return nil, err
	}
	a := &analysis{engine: engine.everything(), comparison: &configuration.Comparison{Issues: []configuration.Issue{}, Sections: []string{}, Items: []configuration.VersionItem{}}}
	whole, issues := configuration.ParseValue(content)
	if len(issues) > 0 {
		return a.refuse(issues)
	}
	a.comparison.Package = whole.Identity()
	if issues, err = a.engine.inspect(ctx, whole, true); err != nil {
		return nil, err
	}
	if len(issues) > 0 {
		return a.refuse(issues)
	}
	if a.layouts, err = loadLayouts(ctx); err != nil {
		return nil, err
	}
	a.whole, a.parts = whole, a.layouts.split(whole.Sections)
	state, err := a.installed(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := a.engine.plan(ctx, whole)
	if err != nil {
		return nil, err
	}
	if err := a.compare(plan, state); err != nil {
		return nil, err
	}
	return a, a.describe(state)
}

func (a *analysis) installed(ctx context.Context) (*installedState, error) {
	state := &installedState{sections: map[string]any{}, changed: map[string]bool{}, unknown: map[string]bool{}}
	version, err := latestVersion(ctx, *a.whole.ID)
	if err != nil || version == nil {
		return state, err
	}
	state.version = version
	if state.kept, err = keptItems(ctx, version.ID); err != nil {
		return nil, err
	}
	install, err := findInstall(ctx, version.InstallID)
	if err != nil {
		return nil, err
	}
	applied, unreadable := configuration.Parse(version.Package)
	original := applied
	if install != nil {
		if written, issues := configuration.Parse(install.Package); len(issues) == 0 {
			original = written
		}
	}
	if original != nil {
		state.sections = original.Sections
	}
	state.parts = a.layouts.split(state.sections)
	if len(unreadable) > 0 {
		for _, key := range a.engine.keys() {
			state.unknown[key] = true
		}
		return state, nil
	}
	return state, a.engine.each(applied, func(section configuration.Section, content any) error {
		items, err := section.Plan(ctx, applied, content)
		if err != nil {
			state.unknown[section.Key()] = true
		}
		for _, item := range items {
			state.changed[item.ID] = item.Action != configuration.Unchanged
		}
		return nil
	})
}

func (a *analysis) compare(plan []configuration.Item, state *installedState) error {
	seen := map[string]bool{}
	for index := range plan {
		planned := &plan[index]
		seen[planned.ID] = true
		proposed, err := a.parts.hash(a.whole.Sections, planned.ID, planned.Section)
		if err != nil {
			return err
		}
		previous, err := state.parts.hash(state.sections, planned.ID, planned.Section)
		if err != nil {
			return err
		}
		item := configuration.VersionItem{
			ID: planned.ID, Section: planned.Section, Kind: planned.Kind, Key: planned.Key, Label: planned.Label,
			PackageStatus: statusUnchanged, PackageChanges: []configuration.Change{}, Plan: planned,
		}
		switch {
		case previous == "":
			item.PackageStatus = statusAdded
		case previous != proposed:
			item.PackageStatus = statusChanged
			item.PackageChanges = packageChanges(state.parts[planned.ID].value, a.parts[planned.ID].value)
		}
		item.LocallyModified = previous != "" && (state.kept[planned.ID] || state.unknown[planned.Section] || state.changed[planned.ID])
		item.Conflict = item.PackageStatus == statusChanged && item.LocallyModified
		a.comparison.Items = append(a.comparison.Items, item)
	}
	for _, id := range sorted(state.parts) {
		if _, still := a.parts[id]; still || seen[id] {
			continue
		}
		part := state.parts[id]
		a.comparison.Items = append(a.comparison.Items, configuration.VersionItem{
			ID: id, Section: part.section, Kind: part.kind, Key: part.key, Label: part.label(),
			PackageStatus: statusRemoved, PackageChanges: packageChanges(part.value, nil),
		})
	}
	return nil
}

func (f *fragment) label() string {
	object, _ := f.value.(map[string]any)
	named, present := object["name"]
	if !present {
		named = object["label"]
	}
	if text, ok := named.(string); ok {
		return text
	}
	return f.key
}

func (a *analysis) describe(state *installedState) (err error) {
	found := a.comparison
	relation := "install"
	var installed any
	if state.version != nil {
		installed = state.version.ID
		relation = map[int]string{1: "upgrade", -1: "downgrade", 0: "reinstall"}[configuration.CompareVersions(*a.whole.Version, state.version.Version)]
	}
	found.Valid, found.Installed, found.Relation = true, state.version, &relation
	found.Sections = a.engine.sections(a.whole, true)
	for index := range found.Items {
		item := &found.Items[index]
		switch item.PackageStatus {
		case statusAdded:
			found.Summary.Added++
		case statusChanged:
			found.Summary.Changed++
		case statusRemoved:
			found.Summary.Removed++
		case statusUnchanged:
			found.Summary.Unchanged++
		}
		if item.LocallyModified {
			found.Summary.LocallyModified++
		}
		if item.Conflict {
			found.Summary.Conflicts++
		}
	}
	found.Fingerprint, err = digest(map[string]any{"installed": installed, "items": found.Items})
	return err
}

func checkResolutions(items []configuration.VersionItem, resolutions map[string]configuration.Resolution) error {
	problems := map[string]string{}
	for id := range resolutions {
		place := slices.IndexFunc(items, func(item configuration.VersionItem) bool { return item.ID == id })
		switch {
		case place < 0:
			problems["resolutions."+id] = "is not an item of the comparison"
		case !items[place].NeedsResolution():
			problems["resolutions."+id] = "is not a conflict that can be resolved"
		}
	}
	return refusedChoices("invalid_resolution", "invalid conflict resolutions", problems)
}

func (a *analysis) keepLocal(ctx context.Context, kept []*configuration.VersionItem) (*configuration.Package, error) {
	merged := *a.whole
	if len(kept) == 0 {
		return &merged, nil
	}
	merged.Sections = maps.Clone(a.whole.Sections)
	wanted := map[string]bool{}
	for _, item := range kept {
		wanted[item.Section] = true
	}
	exported, err := a.engine.export(ctx, wanted)
	if err != nil {
		return nil, err
	}
	local := a.layouts.split(exported)
	for _, item := range kept {
		target, known := a.parts[item.ID]
		if !known {
			continue
		}
		if own, exists := local[item.ID]; exists {
			a.layouts.replace(merged.Sections, target, &own)
		} else {
			a.layouts.replace(merged.Sections, target, nil)
		}
	}
	issues, err := a.engine.inspect(ctx, &merged, true)
	if err == nil && len(issues) > 0 {
		err = refusedPackage(issues)
	}
	return &merged, err
}

func applyVersion(ctx context.Context, content any, request configuration.ApplyVersion) (*configuration.VersionResult, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	a, err := analyze(ctx, content)
	if err != nil {
		return nil, err
	}
	switch {
	case !a.comparison.Valid:
		return nil, refusedPackage(a.comparison.Issues)
	case a.comparison.Fingerprint != request.Fingerprint:
		return nil, outdated("the organization or the installed version changed since the comparison; compare again")
	}
	if err := checkResolutions(a.comparison.Items, request.Resolutions); err != nil {
		return nil, err
	}
	var kept []*configuration.VersionItem
	for index := range a.comparison.Items {
		if item := &a.comparison.Items[index]; item.Conflict && request.Resolutions[item.ID] != configuration.AcceptPackage {
			kept = append(kept, item)
		}
	}
	merged, err := a.keepLocal(ctx, kept)
	if err != nil {
		return nil, err
	}
	plan, err := a.engine.plan(ctx, merged)
	if err != nil {
		return nil, err
	}
	decisions := configuration.Decisions{}
	for _, item := range plan {
		if item.Action != configuration.SkipConflict {
			continue
		}
		decisions[item.ID] = configuration.Skip
		if request.Resolutions[item.ID] == configuration.AcceptPackage {
			decisions[item.ID] = configuration.ApplyConflict
		}
	}
	return a.install(ctx, content, &request, &installation{merged: merged, plan: plan, kept: kept, decisions: decisions})
}

func (a *analysis) versionOf(merged *configuration.Package, content any, install *configuration.Install, request *configuration.ApplyVersion) (*configuration.InstalledVersion, error) {
	written, err := payload.Encode(merged)
	if err != nil {
		return nil, err
	}
	hash, err := digest(content)
	if request.Checksum != nil {
		hash = cmp.Or(*request.Checksum, hash)
	}
	return &configuration.InstalledVersion{
		ID: clock.NewID(), PackageID: *a.whole.ID, Version: *a.whole.Version, Name: a.whole.Name, InstallID: install.ID, Origin: request.Origin,
		Hash: hash, Package: written, InstalledBy: install.InstalledBy, InstalledAt: install.InstalledAt,
	}, err
}

func (a *analysis) install(ctx context.Context, content any, request *configuration.ApplyVersion, made *installation) (*configuration.VersionResult, error) {
	items, err := made.items(a)
	if err != nil {
		return nil, err
	}
	result := &configuration.VersionResult{KeptLocal: made.keptIDs()}
	if a.comparison.Installed != nil {
		result.PreviousVersion = &a.comparison.Installed.Version
	}
	_, result.Summary = made.decisions.Outcome(made.plan)
	summary := summaryOf(result.Summary, a.engine.sections(made.merged, true))
	summary["package_id"], summary["version"], summary["kept_local"] = *a.whole.ID, *a.whole.Version, len(made.kept)
	install, err := newInstall(ctx, a.whole, nil, content, summary)
	if err != nil {
		return nil, err
	}
	if result.Version, err = a.versionOf(made.merged, content, install, request); err != nil {
		return nil, err
	}
	return result, a.engine.execute(ctx, made.merged, made.decisions, install, func(ctx context.Context, tx *database.Tx) error {
		if err := insertVersion(ctx, tx, result.Version, items); err != nil {
			return err
		}
		return recordVersion(ctx, tx, result, summary, items)
	})
}

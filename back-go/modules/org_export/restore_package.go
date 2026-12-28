package org_export

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"aphel/administration"
	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/module"
)

const mostCorrections = 10

type pack map[string]any

func (r *restoring) installable(ctx context.Context) (pack, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	catalog, err := administration.OrganizationCatalog(ctx)
	if err != nil {
		return nil, err
	}
	owners, kept := sectionOwners(app), map[string]any{}
	for key, content := range r.sections() {
		if owners[key] == "" {
			r.report.warn("config/package.json: the section %s is not known by this Aphel and was left out", key)
			continue
		}
		kept[key] = content
	}
	if roles, listed := kept[configuration.RolesSection].([]any); listed {
		kept[configuration.RolesSection] = grantable(roles, permissionsOf(catalog))
	}
	written := maps.Clone(r.packaged)
	written["sections"] = kept
	return written, nil
}

func (p pack) without(issues []configuration.Issue) (removed []string) {
	sections, _ := p["sections"].(map[string]any)
	lists := map[string]map[int]string{}
	for _, issue := range issues {
		path, within := strings.CutPrefix(issue.Path, "sections.")
		if !within {
			continue
		}
		section := ""
		for key := range sections {
			if (path == key || strings.HasPrefix(path, key+".")) && len(key) > len(section) {
				section = key
			}
		}
		if section == "" {
			continue
		}
		list, place := entryOf(sections[section], section, strings.TrimPrefix(strings.TrimPrefix(path, section), "."))
		if lists[list] == nil {
			lists[list] = map[int]string{}
		}
		lists[list][place] = issue.Path + ": " + issue.Message
	}
	for _, list := range slices.Sorted(maps.Keys(lists)) {
		for _, place := range slices.Backward(slices.Sorted(maps.Keys(lists[list]))) {
			if drop(sections, list, place) {
				removed = append(removed, lists[list][place])
			}
		}
	}
	return removed
}

func entryOf(content any, section, path string) (list string, place int) {
	parts := strings.Split(path, ".")
	for index, part := range parts {
		if entries, listed := content.([]any); listed {
			place, err := strconv.Atoi(part)
			if err != nil || place < 0 || place >= len(entries) {
				break
			}
			return strings.Join(append([]string{section}, parts[:index]...), "\x00"), place
		}
		named, _ := content.(map[string]any)
		if named[part] == nil {
			break
		}
		content = named[part]
	}
	return section, -1
}

func drop(sections map[string]any, list string, place int) bool {
	steps := strings.Split(list, "\x00")
	if place < 0 {
		_, present := sections[steps[0]]
		delete(sections, steps[0])
		return present
	}
	holder := sections
	for _, step := range steps[:len(steps)-1] {
		holder, _ = holder[step].(map[string]any)
	}
	last := steps[len(steps)-1]
	entries, _ := holder[last].([]any)
	if place >= len(entries) {
		return false
	}
	holder[last] = slices.Delete(slices.Clone(entries), place, place+1)
	return true
}

func (r *restoring) plan(ctx context.Context, packages configuration.Packages, content pack) (configuration.Source, *configuration.Plan, error) {
	for corrections := 0; ; corrections++ {
		written, err := json.Marshal(content)
		if err != nil {
			return configuration.Source{}, nil, err
		}
		source := configuration.Source{Package: written}
		plan, err := packages.Plan(ctx, source)
		if err != nil || plan.Valid {
			return source, plan, err
		}
		removed := content.without(plan.Issues)
		if len(removed) == 0 || corrections == mostCorrections {
			violations := make([]fault.Violation, len(plan.Issues))
			for index, issue := range plan.Issues {
				violations[index] = fault.Violation{Field: issue.Path, Message: issue.Message}
			}
			failure := fault.From(fault.Fields("the configuration package of the export is not valid here", violations...))
			failure.Code = configuration.CodeInvalidPackage
			return source, nil, failure
		}
		for _, problem := range removed {
			r.report.warn("config/package.json: an entry was left out (%s)", problem)
		}
	}
}

func (r *restoring) configure(ctx context.Context) (any, error) {
	if r.packaged == nil {
		return map[string]any{"skipped": true}, nil
	}
	content, err := r.installable(ctx)
	if err != nil {
		return nil, err
	}
	packages, err := configuration.PackagesOf(ctx)
	if err != nil {
		return nil, err
	}
	source, plan, err := r.plan(ctx, packages, content)
	if err != nil {
		return nil, err
	}
	for _, key := range plan.SkippedSections {
		if entries, listed := r.sections()[key].([]any); !listed || len(entries) > 0 {
			r.report.warn("config/package.json: the section %s belongs to a module that is not enabled and was left out", key)
		}
	}
	decisions, unresolved := configuration.Decisions{}, []string{}
	for index := range plan.Items {
		item := &plan.Items[index]
		if item.Action != configuration.SkipConflict {
			continue
		}
		if item.Resolvable() {
			decisions[item.ID] = configuration.ApplyConflict
		} else {
			unresolved = append(unresolved, item.ID)
		}
	}
	applied, err := packages.Apply(ctx, configuration.ApplyRequest{Source: source, Decisions: decisions, Fingerprint: plan.Fingerprint})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"install_id": applied.Install.ID, "create": applied.Summary.Create, "update": applied.Summary.Update,
		"skip_conflict": applied.Summary.SkipConflict, "unchanged": applied.Summary.Unchanged, "unresolved_conflicts": unresolved,
	}, nil
}

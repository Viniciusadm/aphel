package config_packages

import (
	"context"
	"slices"

	"aphel/change"
	"aphel/contracts/configuration"
	"aphel/database"
)

const (
	versionRecord  = "config_package_version"
	versionApplied = "config_package.version_applied"

	resolutionApplied   = "applied"
	resolutionUnchanged = "unchanged"
	resolutionKept      = "kept_local"
	resolutionSkipped   = "skipped"
)

type installation struct {
	merged    *configuration.Package
	plan      []configuration.Item
	kept      []*configuration.VersionItem
	decisions configuration.Decisions
}

func (i *installation) keptIDs() []string {
	ids := make([]string, len(i.kept))
	for index, item := range i.kept {
		ids[index] = item.ID
	}
	slices.Sort(ids)
	return ids
}

func (i *installation) items(a *analysis) ([]versionItem, error) {
	kept, planned := map[string]bool{}, map[string]bool{}
	for _, item := range i.kept {
		kept[item.ID] = true
	}
	items := make([]versionItem, 0, len(i.plan))
	for index := range i.plan {
		item := &i.plan[index]
		planned[item.ID] = true
		hash, err := a.parts.hash(a.whole.Sections, item.ID, item.Section)
		if err != nil {
			return nil, err
		}
		resolution := resolutionSkipped
		switch {
		case kept[item.ID]:
			resolution = resolutionKept
		case i.decisions.Executes(item):
			resolution = resolutionApplied
		case item.Action == configuration.Unchanged:
			resolution = resolutionUnchanged
		}
		items = append(items, versionItem{item.ID, item.Section, item.Kind, item.Key, hash, resolution})
	}
	for _, item := range i.kept {
		if planned[item.ID] {
			continue
		}
		hash, err := a.parts.hash(nil, item.ID, item.Section)
		if err != nil {
			return nil, err
		}
		items = append(items, versionItem{item.ID, item.Section, item.Kind, item.Key, hash, resolutionKept})
	}
	return items, nil
}

func recordVersion(ctx context.Context, tx *database.Tx, result *configuration.VersionResult, summary map[string]any, items []versionItem) error {
	version := result.Version
	var previous any
	if result.PreviousVersion != nil {
		previous = *result.PreviousVersion
	}
	changes := []change.Field{{Field: "version", Old: previous, New: version.Version}}
	for _, item := range items {
		if item.resolution == resolutionApplied || item.resolution == resolutionKept {
			changes = append(changes, change.Field{Field: item.id, New: item.resolution})
		}
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: versionRecord, ID: version.ID}, Type: versionApplied, Changes: changes,
		Payload: map[string]any{
			"version_id": version.ID, "install_id": version.InstallID, "package_id": version.PackageID, "version": version.Version,
			"previous_version": previous, "origin": version.Origin, "summary": summary, "kept_local": result.KeptLocal,
		},
	})
}

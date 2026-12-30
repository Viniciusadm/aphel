package setup

import (
	"cmp"
	"context"
	"slices"

	"aphel/database"
	"aphel/fault"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/store"
)

const codeOverlap = "plugin_conflicts_unacknowledged"

var contested = []string{manifest.Saving, manifest.Validating, manifest.Deleting, manifest.Archiving}

type Conflict struct {
	Kind      string `json:"kind"`
	Target    string `json:"target"`
	Other     string `json:"other_plugin"`
	OtherName string `json:"other_name"`
}

func Conflicts(ctx context.Context, q database.Querier, candidate *manifest.Manifest) ([]Conflict, error) {
	others, err := store.List(ctx, q)
	if err != nil {
		return nil, err
	}
	return conflictsWith(candidate, others), nil
}

func conflictsWith(candidate *manifest.Manifest, others []store.Installed) []Conflict {
	found := []Conflict{}
	for index := range others {
		other := &others[index]
		if !other.Enabled || other.Key == candidate.Key {
			continue
		}
		add := func(kind, target string) {
			found = append(found, Conflict{Kind: kind, Target: target, Other: other.Key, OtherName: other.Manifest.Name})
		}
		for _, target := range overlaps(candidate, other.Manifest) {
			add("hook_overlap", target)
		}
		for _, known := range candidate.RolePresets {
			if preset(other.Manifest, known.Key) != nil {
				add("role_preset_key", known.Key)
			}
		}
	}
	slices.SortFunc(found, func(left, right Conflict) int {
		return cmp.Or(cmp.Compare(left.Other, right.Other), cmp.Compare(left.Kind, right.Kind), cmp.Compare(left.Target, right.Target))
	})
	return slices.Compact(found)
}

func overlaps(candidate, other *manifest.Manifest) []string {
	var found []string
	for _, wanted := range candidate.Hooks.Subscribe {
		if !slices.Contains(contested, wanted.Hook) {
			continue
		}
		for _, recordType := range wanted.RecordTypes {
			owned := slices.Contains(candidate.RecordTypes(), recordType) || slices.Contains(other.RecordTypes(), recordType)
			if !owned && slices.ContainsFunc(other.Hooks.Subscribe, func(known manifest.Subscription) bool {
				return known.Hook == wanted.Hook && slices.Contains(known.RecordTypes, recordType)
			}) {
				found = append(found, wanted.Hook+" ("+recordType+")")
			}
		}
	}
	return found
}

func Acknowledged(conflicts []Conflict, acknowledged bool) error {
	if len(conflicts) == 0 || acknowledged {
		return nil
	}
	return fault.New(fault.Conflict, codeOverlap, "this plugin overlaps with another installed plugin").
		WithDetails(map[string]any{"conflicts": conflicts})
}

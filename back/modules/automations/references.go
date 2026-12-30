package automations

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/fault"
	"aphel/portable"
	"aphel/query"
)

type linkKind struct {
	name string
	kind string
}

type link struct {
	idField  string
	keyField string
	linkKind
}

var (
	toTag      = linkKind{"tag", "tagging.tag"}
	toStage    = linkKind{"stage", crm.PipelineStage}
	toActivity = linkKind{"activity type", "tasks.activity_type"}
	toSequence = linkKind{"sequence", "sequences.sequence"}
	toSegment  = linkKind{"segment", "segments.segment"}

	actionLinks = []link{
		{"tag_id", "tag", toTag}, {"stage_id", "stage", toStage}, {"activity_type_id", "activity_type", toActivity}, {"sequence_id", "sequence", toSequence},
	}
	triggerLinks = []link{{"from_stage_id", "from_stage", toStage}, {"to_stage_id", "to_stage", toStage}, {"segment_id", "segment", toSegment}}
)

type lookup func(kind linkKind, written string) string

type keyIndex struct {
	keys      map[linkKind]map[string]string
	ids       map[linkKind]map[string]string
	pipelines map[string]string
}

func loadIndex(ctx context.Context) (*keyIndex, error) {
	index := &keyIndex{keys: map[linkKind]map[string]string{}, ids: map[linkKind]map[string]string{}, pipelines: map[string]string{}}
	pipelines, err := configuration.ReferenceKeys(ctx, crm.Pipeline)
	if err != nil {
		return nil, err
	}
	for id, key := range pipelines {
		index.pipelines[key] = id
	}
	for _, kind := range []linkKind{toStage, toTag, toActivity, toSequence, toSegment} {
		found, err := configuration.ReferenceKeys(ctx, kind.kind)
		if err != nil {
			return nil, err
		}
		keys, ids := map[string]string{}, map[string]string{}
		for id, key := range found {
			if kind == toStage {
				pipeline, stage, split := strings.Cut(key, "/")
				if !split {
					return nil, fault.New(fault.Configuration, "", "invalid portable stage key")
				}
				if index.pipelines[pipeline] == "" {
					return nil, fault.New(fault.Configuration, "", "portable stage pipeline is missing")
				}
				key = pipeline + "." + stage
			}
			keys[id], ids[key] = key, id
		}
		index.keys[kind], index.ids[kind] = keys, ids
	}
	return index, nil
}

func (i *keyIndex) keyOf(kind linkKind, written string) string {
	id, _ := clock.ParseID(strings.TrimSpace(written))
	return i.keys[kind][id]
}

func (i *keyIndex) idOf(applied *configuration.Applied) lookup {
	return func(kind linkKind, key string) string {
		if kind == toSegment {
			return i.ids[kind][key]
		}
		stored := key
		if kind == toStage {
			stored = strings.Replace(key, ".", "/", 1)
		}
		if id := applied.Resolved(kind.kind, stored); id != "" {
			return id
		}
		return i.ids[kind][key]
	}
}

func swap(content map[string]any, links []link, toIDs bool, translate lookup) {
	for _, known := range links {
		from, to := known.idField, known.keyField
		if toIDs {
			from, to = to, from
		}
		if written, ok := content[from].(string); ok {
			if translated := translate(known.linkKind, written); translated != "" {
				delete(content, from)
				content[to] = translated
			}
		}
	}
}

func missingLinks(content map[string]any, links []link, translate lookup) (missing []string) {
	for _, known := range links {
		if key, ok := content[known.keyField].(string); ok && translate(known.linkKind, key) == "" {
			missing = append(missing, known.name+" "+key)
		}
	}
	return missing
}

func eachAction(definition any, visit func(action string, config map[string]any)) {
	members, _ := definition.(map[string]any)
	steps, _ := members["steps"].([]any)
	for _, written := range steps {
		step, _ := written.(map[string]any)
		if step["type"] != "action" {
			continue
		}
		action, _ := step["action"].(string)
		if config, ok := step["config"].(map[string]any); ok {
			visit(action, config)
		}
	}
}

func segmentIn(content map[string]any) (string, bool) {
	if content["operator"] != string(query.InSavedFilter) {
		return "", false
	}
	written, ok := content["value"].(string)
	return written, ok
}

func swapSegments(value any, translate lookup) (missing []string) {
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			missing = append(missing, swapSegments(item, translate)...)
		}
	case map[string]any:
		if written, found := segmentIn(value); found {
			if translated := translate(toSegment, written); translated != "" {
				value["value"] = translated
			} else if !isID(written) {
				missing = append(missing, toSegment.name+" "+written)
			}
		}
		for _, item := range value {
			missing = append(missing, swapSegments(item, translate)...)
		}
	}
	return missing
}

func isID(written string) bool {
	written = strings.TrimSpace(written)
	_, valid := clock.ParseID(written)
	return valid && len(written) == 36
}

type available map[linkKind]map[string]bool

func (a available) check(content map[string]any, path string, links []link, issues *portable.Issues) {
	for _, known := range links {
		written, given := content[known.keyField]
		key, isText := written.(string)
		switch {
		case given && !isText:
			issues.Add(path+"."+known.keyField, "invalid_reference", "must be a key")
		case given && !a[known.linkKind][key]:
			issues.Add(path+"."+known.keyField, "unknown_reference", known.name+" "+key+" exists neither in the package nor in the organization")
		}
	}
}

func (a available) checkSegments(value any, path string, issues *portable.Issues) {
	switch value := value.(type) {
	case []any:
		for index, item := range value {
			a.checkSegments(item, path+"."+strconv.Itoa(index), issues)
		}
	case map[string]any:
		if written, found := segmentIn(value); found && !isID(written) && !a[toSegment][written] {
			issues.Add(path+".value", "unknown_reference",
				"segment "+written+" does not exist in the organization; segments are not part of packages and must be created before installing")
		}
		for _, key := range slices.Sorted(maps.Keys(value)) {
			a.checkSegments(value[key], path+"."+key, issues)
		}
	}
}

func availableIn(ctx context.Context, whole *configuration.Package, index *keyIndex) (available, error) {
	found := available{toSegment: {}}
	for _, kind := range []linkKind{toTag, toActivity, toSequence, toStage} {
		declared, err := configuration.PackageReferenceKeys(ctx, whole, kind.kind)
		if err != nil {
			return nil, err
		}
		found[kind] = map[string]bool{}
		for key := range declared {
			if kind == toStage {
				key = strings.Replace(key, "/", ".", 1)
			}
			found[kind][key] = true
		}
	}
	for kind, ids := range index.ids {
		for key := range ids {
			found[kind][key] = true
		}
	}
	return found, nil
}

func idsWithin(value any, path string) (found [][2]string) {
	switch value := value.(type) {
	case string:
		if isID(value) {
			found = append(found, [2]string{path, strings.TrimSpace(value)})
		}
	case []any:
		for index, item := range value {
			found = append(found, idsWithin(item, path+"."+strconv.Itoa(index))...)
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			found = append(found, idsWithin(value[key], path+"."+key)...)
		}
	}
	return found
}

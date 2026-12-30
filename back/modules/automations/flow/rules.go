package flow

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"aphel/fault"
	"aphel/fields"
)

var (
	recordExtras = []string{"id", "title", "name", customAlias, customKey, "created_at", "updated_at"}
	allowedRest  = map[string][]string{"automation": {"id", "name", "key"}, "run": {"id", "depth"}}
)

func TemplateProblems(set *fields.Set, config any, path string, problems *fault.Problems) {
	switch config := config.(type) {
	case string:
		parsed, err := parseTemplate(config)
		if err != nil {
			problems.Check(path, err.Error())
			return
		}
		for _, part := range parsed {
			if part.expression != nil && len(part.expression.path) > 0 {
				problems.Check(path, pathProblem(set, part.expression.path))
			}
		}
	case []any:
		for index, item := range config {
			TemplateProblems(set, item, fmt.Sprintf("%s.%d", path, index), problems)
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(config)) {
			TemplateProblems(set, config[key], path+"."+key, problems)
		}
	}
}

func pathProblem(set *fields.Set, path []string) string {
	root := path[0]
	if len(path) == 1 {
		if root == "record" || root == "trigger" {
			return ""
		}
		return unavailableRoot(path)
	}
	key := path[1]
	switch {
	case root == "record" && len(path) > 2 && (key == customAlias || key == customKey):
		if known := set.Active(path[2]); known == nil || !known.Custom() {
			return fmt.Sprintf("record.custom.%s is not a custom field of this record type", path[2])
		}
	case root == "record":
		if set.Active(key) == nil && !slices.Contains(recordExtras, key) && set.Active(key+"_id") == nil {
			return fmt.Sprintf("record.%s is not a field of this record type", key)
		}
	case root == "trigger":
		return triggerProblem(key)
	case len(path) != 2 || !slices.Contains(allowedRest[root], key):
		return unavailableRoot(path)
	}
	return ""
}

func triggerProblem(key string) string {
	if slices.Contains(TriggerPaths, key) {
		return ""
	}
	return fmt.Sprintf("trigger.%s is not available (use %s)", key, strings.Join(TriggerPaths, ", "))
}

func unavailableRoot(path []string) string {
	roots := "record, trigger, automation, run, now, today"
	if slices.Contains(Roots, path[0]) {
		roots = "record, trigger, automation.id|name|key, run.id|depth, now, today"
	}
	return fmt.Sprintf("%s is not available (roots: %s)", strings.Join(path, "."), roots)
}

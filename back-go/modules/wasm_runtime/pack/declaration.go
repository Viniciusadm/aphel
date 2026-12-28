package pack

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/payload"
	"aphel/version"
)

var (
	keyShape      = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	resourceShape = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)*$`)
)

const longestResource = 80

func sortedKeys[T any](entries map[string]T) []string { return slices.Sorted(maps.Keys(entries)) }

func declaration(contents map[string][]byte) (*Manifest, error) {
	text, present := contents[File]
	if !present {
		return nil, Invalid("the pack has no pack.toml")
	}
	if !utf8.Valid(text) {
		return nil, Invalid("pack.toml is not UTF-8")
	}
	table, err := manifest.Table(string(text))
	if err != nil {
		return nil, Invalid("pack.toml is invalid: " + err.Error())
	}
	declared := &Manifest{}
	if err := payload.Convert(table, declared); err != nil {
		return nil, Invalid("pack.toml is invalid: " + err.Error())
	}
	return declared, declared.check()
}

func (m *Manifest) check() error {
	var problems fault.Problems
	refuse := func(wrong bool, field, problem string) {
		if wrong {
			problems.Check(field, problem)
		}
	}
	refuse(len(m.Key) > longestKey || !keyShape.MatchString(m.Key), "key", "must be a lowercase key of at most 48 characters")
	refuse(strings.TrimSpace(m.Name) == "" || len(m.Name) > longestName, "name", "must have between 1 and 120 characters")
	refuse(!version.Valid(m.Version), "version", "must be a semantic version such as 1.0.0")
	if m.RequiresAphel != nil {
		_, valid := version.ParseRequirement(*m.RequiresAphel)
		refuse(!valid, "requires_aphel", "must be a version requirement such as >=0.2.0")
	}
	_, unordered := m.Order()
	problems = append(problems, unordered...)
	refuse(len(m.Plugins) > mostPlugins, "plugins", fmt.Sprintf("must list at most %d plugins", mostPlugins))
	refuse(len(m.Plugins)+len(m.Modules)+len(m.Configuration)+len(m.Resources) == 0, "plugins",
		"the pack must bring plugins, modules, configuration or provisioned resources")
	refuse(len(m.Configuration) > mostFolders, "configuration", fmt.Sprintf("must list at most %d folders", mostFolders))
	return refused(CodeInvalid, "invalid pack.toml", problems)
}

func (m *Manifest) Order() ([]*Resource, fault.Problems) {
	problems := m.checkResources()
	if len(problems) > 0 {
		return nil, problems
	}
	var order []*Resource
	placed := map[string]bool{}
	for len(order) < len(m.Resources) {
		before := len(order)
		for index := range m.Resources {
			known := &m.Resources[index]
			if !placed[known.Key] && !slices.ContainsFunc(known.DependsOn, func(needed string) bool { return !placed[needed] }) {
				placed[known.Key] = true
				order = append(order, known)
			}
		}
		if len(order) == before {
			problems.Check("provision", "depends_on forms a cycle")
			return nil, problems
		}
	}
	return order, nil
}

func (m *Manifest) checkResources() (problems fault.Problems) {
	keys := map[string]bool{}
	if len(m.Resources) > mostResources {
		problems.Check("provision", fmt.Sprintf("must list at most %d resources", mostResources))
	}
	for index := range m.Resources {
		known, path := &m.Resources[index], fmt.Sprintf("provision[%d]", index)
		if len(known.Key) > longestResource || !resourceShape.MatchString(known.Key) {
			problems.Check(path+".key", "must be dotted lowercase segments such as blog.collection")
		}
		if keys[known.Key] {
			problems.Check(path+".key", "must be unique")
		}
		keys[known.Key] = true
		if _, table := known.Data.(map[string]any); !table {
			problems.Check(path+".data", "must be a table")
		}
	}
	for index := range m.Resources {
		for _, needed := range m.Resources[index].DependsOn {
			if !keys[needed] {
				problems.Check(fmt.Sprintf("provision[%d].depends_on", index), needed+" is not a resource of the pack")
			}
		}
	}
	return problems
}

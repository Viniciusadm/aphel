package pack

import (
	"cmp"
	"slices"
	"strings"

	"aphel/fault"
	"aphel/modules/wasm_runtime/manifest"
)

const (
	codeCycle   = "plugin_pack_dependency_cycle"
	codeMissing = "plugin_pack_missing_dependency"
)

type needs map[int]bool

func ordered(members []Member) ([]Member, error) {
	remaining := dependencies(members)
	placed := make([]Member, 0, len(members))
	for len(placed) < len(members) {
		next := -1
		for index, needed := range remaining {
			if len(needed) == 0 && (next < 0 || cmp.Less(members[index].Manifest().Key, members[next].Manifest().Key)) {
				next = index
			}
		}
		if next < 0 {
			return nil, cycle(members, remaining)
		}
		placed = append(placed, members[next])
		delete(remaining, next)
		for _, needed := range remaining {
			delete(needed, next)
		}
	}
	return placed, nil
}

func cycle(members []Member, remaining map[int]needs) error {
	var keys []string
	for index := range members {
		if _, waiting := remaining[index]; waiting {
			keys = append(keys, members[index].Manifest().Key)
		}
	}
	return fault.New(fault.Validation, codeCycle, "these plugins depend on each other in a cycle: "+strings.Join(keys, ", ")).
		WithDetails(map[string]any{"plugins": keys})
}

func dependencies(members []Member) map[int]needs {
	byKey := map[string]int{}
	for index := range members {
		byKey[members[index].Manifest().Key] = index
	}
	found := map[int]needs{}
	for index := range members {
		declared, needed := members[index].Manifest(), needs{}
		owned := func(name string) {
			if owner, _, dotted := strings.Cut(name, "."); dotted {
				if at, known := byKey[owner]; known {
					needed[at] = true
				}
			}
		}
		for other := range members {
			offered := members[other].Manifest()
			if slices.ContainsFunc(declared.Operations, func(key string) bool { return offered.ProvidedOperation(key) != nil }) ||
				slices.ContainsFunc(declared.Uses.Required, func(contract string) bool { return slices.Contains(offered.Provides.Contracts, contract) }) {
				needed[other] = true
			}
		}
		for _, event := range declared.Events {
			if name, custom := strings.CutPrefix(event, manifest.EventPrefix); custom {
				owned(name)
			}
		}
		for _, target := range declared.Targets() {
			owned(target)
		}
		for _, setting := range declared.Settings {
			if setting.OptionsFrom != nil {
				owned(setting.OptionsFrom.Entity)
			}
		}
		delete(needed, index)
		found[index] = needed
	}
	return found
}

func (p *Pack) Operations() []string {
	var provided []string
	for index := range p.Members {
		for _, operation := range p.Members[index].Manifest().Provides.Operations {
			provided = append(provided, operation.Key)
		}
	}
	return provided
}

type missing struct {
	Plugin    string `json:"plugin"`
	Operation string `json:"operation"`
}

func (p *Pack) CheckOperations(host []string) error {
	provided := append(p.Operations(), host...)
	var absent []missing
	var described []string
	for index := range p.Members {
		declared := p.Members[index].Manifest()
		for _, operation := range declared.Operations {
			if !slices.Contains(provided, operation) {
				absent = append(absent, missing{declared.Key, operation})
				described = append(described, declared.Key+" needs "+operation)
			}
		}
	}
	if len(absent) == 0 {
		return nil
	}
	return fault.New(fault.Validation, codeMissing,
		"the pack needs operations that neither this Aphel nor the pack offer: "+strings.Join(described, "; ")).
		WithDetails(map[string]any{"missing": absent})
}

package module

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const kernelKey = "kernel"

func inOrder(declared []Module) ([]Module, error) {
	waiting := slices.Clone(declared)
	slices.SortFunc(waiting, func(a, b Module) int { return cmp.Compare(a.Key, b.Key) })
	known := map[string]bool{}
	for _, one := range waiting {
		if known[one.Key] {
			return nil, fmt.Errorf("module %s is declared twice", one.Key)
		}
		known[one.Key] = true
	}
	loaded := map[string]bool{}
	ready := func(one Module) bool {
		blocked := func(before string) bool { return known[before] && before != one.Key && !loaded[before] }
		return !slices.ContainsFunc(one.Requires, blocked) && !slices.ContainsFunc(one.After, blocked) && !blocked(kernelKey)
	}
	ordered := make([]Module, 0, len(waiting))
	for len(waiting) > 0 {
		next := slices.IndexFunc(waiting, ready)
		if next < 0 {
			var keys []string
			for _, one := range waiting {
				keys = append(keys, one.Key)
			}
			return nil, fmt.Errorf("modules depend on each other in a cycle: %s", strings.Join(keys, ", "))
		}
		loaded[waiting[next].Key] = true
		ordered = append(ordered, waiting[next])
		waiting = slices.Delete(waiting, next, next+1)
	}
	return ordered, nil
}

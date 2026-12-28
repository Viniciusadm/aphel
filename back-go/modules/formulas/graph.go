package formulas

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"aphel/field"
	"aphel/formula"
)

type node struct{ kind, key string }

func (n node) label() string { return n.kind + "." + n.key }

func labels(path []node) string {
	named := make([]string, len(path))
	for index, step := range path {
		named[index] = step.label()
	}
	return strings.Join(named, " → ")
}

type step struct {
	definition *field.Definition
	compiled   *formula.Compiled
}

type plan struct {
	*subject
	steps []step
}

func planOf(described *subject) *plan {
	pending := map[string]*step{}
	for _, known := range described.fields {
		if known.IsFormula() {
			compiled, _ := formula.Compile(known.Config.Expression, described)
			pending[known.Key] = &step{known.Definition, compiled}
		}
	}
	ordered := &plan{subject: described}
	waits := func(key string) bool {
		if pending[key].compiled == nil {
			return false
		}
		for needed := range pending[key].compiled.Fields {
			if needed != key && pending[needed] != nil {
				return true
			}
		}
		return false
	}
	for len(pending) > 0 {
		keys := slices.Sorted(maps.Keys(pending))
		ready := slices.DeleteFunc(slices.Clone(keys), waits)
		cyclic := len(ready) == 0
		if cyclic {
			ready = keys
		}
		for _, key := range ready {
			if cyclic {
				pending[key].compiled = nil
			}
			ordered.steps = append(ordered.steps, *pending[key])
		}
		for _, key := range ready {
			delete(pending, key)
		}
	}
	return ordered
}

func (p *plan) aggregates() map[formula.Aggregate]bool {
	found := map[formula.Aggregate]bool{}
	for _, known := range p.steps {
		if known.compiled != nil {
			maps.Copy(found, known.compiled.Aggregates)
		}
	}
	return found
}

func (p *plan) over(kind string) []*relation {
	var found []*relation
	for index := range p.relations {
		known := &p.relations[index]
		if !known.reaches(kind) {
			continue
		}
		for aggregate := range p.aggregates() {
			if aggregate.Relation == known.key {
				found = append(found, known)
				break
			}
		}
	}
	return found
}

func edges(described *subject, compiled *formula.Compiled) []node {
	found := map[node]bool{}
	for key := range compiled.Fields {
		if known := described.find(key); known != nil && known.IsFormula() {
			found[node{described.entity.Type, key}] = true
		}
	}
	for aggregate := range compiled.Aggregates {
		related := described.relation(aggregate.Relation)
		if related == nil || related.target == nil {
			continue
		}
		if known := related.field(aggregate.Field); known != nil && known.formula {
			found[node{related.target.Type, aggregate.Field}] = true
		}
	}
	return slices.SortedFunc(maps.Keys(found), func(a, b node) int { return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.key, b.key)) })
}

func (w *workspace) edges(ctx context.Context, from node) ([]node, error) {
	entity := w.registry.Find(from.kind)
	if entity == nil {
		return nil, nil
	}
	described, err := w.subject(ctx, entity)
	if err != nil {
		return nil, err
	}
	known := described.find(from.key)
	if known == nil || !known.IsFormula() {
		return nil, nil
	}
	compiled, problems := formula.Compile(known.Config.Expression, described)
	if problems != nil {
		return nil, nil
	}
	return edges(described, compiled), nil
}

func (w *workspace) cycle(ctx context.Context, start node) ([]node, error) {
	explored := map[node]bool{}
	var walk func(path []node) ([]node, error)
	walk = func(path []node) ([]node, error) {
		current := path[len(path)-1]
		following, err := w.edges(ctx, current)
		if err != nil {
			return nil, err
		}
		for _, next := range following {
			if next == start {
				return append(path, start), nil
			}
			if explored[next] || slices.Contains(path, next) {
				continue
			}
			if found, err := walk(append(slices.Clone(path), next)); err != nil || found != nil {
				return found, err
			}
		}
		explored[current] = true
		return nil, nil
	}
	return walk([]node{start})
}

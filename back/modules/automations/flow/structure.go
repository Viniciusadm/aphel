package flow

import (
	"fmt"
	"regexp"

	"aphel/fault"
	"aphel/query"
)

const (
	MostSteps   = 50
	LargestSize = 256 * 1024

	mostCases = 10
)

var identifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type PlacedFilter struct {
	Path   string
	Filter *query.Filter
}

func StepPath(index int) string { return fmt.Sprintf("definition.steps.%d", index) }

func (d *Definition) Filters() []PlacedFilter {
	var found []PlacedFilter
	for index := range d.Steps {
		step, path := &d.Steps[index], StepPath(index)
		if step.Filter != nil {
			found = append(found, PlacedFilter{path + ".filter", step.Filter})
		}
		for position := range step.Cases {
			found = append(found, PlacedFilter{fmt.Sprintf("%s.cases.%d.filter", path, position), &step.Cases[position].Filter})
		}
		if step.Recheck != nil {
			found = append(found, PlacedFilter{path + ".recheck", step.Recheck})
		}
	}
	return found
}

func (d *Definition) StructureProblems() (problems fault.Problems) {
	if len(d.Steps) > MostSteps {
		problems.Check("definition.steps", fmt.Sprintf("an automation can have at most %d steps", MostSteps))
		return problems
	}
	known := map[string]bool{}
	for index := range d.Steps {
		step := &d.Steps[index]
		switch path := StepPath(index) + ".id"; {
		case !identifier.MatchString(step.ID):
			problems.Check(path, "must have 1 to 64 letters, digits, '_' or '-'")
		case known[step.ID]:
			problems.Check(path, "is used by another step")
		default:
			known[step.ID] = true
		}
		if step.Kind == Branch {
			step.caseProblems(StepPath(index)+".cases", &problems)
		}
	}
	if len(problems) > 0 {
		return problems
	}
	if d.linkProblems(known, &problems); len(problems) > 0 {
		return problems
	}
	d.pathProblems(known, &problems)
	return problems
}

func (s *Step) caseProblems(path string, problems *fault.Problems) {
	if len(s.Cases) == 0 || len(s.Cases) > mostCases {
		problems.Check(path, fmt.Sprintf("must have 1 to %d cases", mostCases))
	}
	keys := map[string]bool{}
	for index := range s.Cases {
		key := s.Cases[index].Key
		if !identifier.MatchString(key) || keys[key] {
			problems.Check(fmt.Sprintf("%s.%d.key", path, index), "must be unique and have 1 to 64 letters, digits, '_' or '-'")
			continue
		}
		keys[key] = true
	}
}

func (d *Definition) linkProblems(known map[string]bool, problems *fault.Problems) {
	for index := range d.Steps {
		for _, next := range d.Steps[index].Successors() {
			if !known[next] {
				problems.Check(StepPath(index), "points to the unknown step "+next)
			} else if next == d.Steps[index].ID {
				problems.Check(StepPath(index), "cannot point to itself")
			}
		}
	}
}

func (d *Definition) pathProblems(known map[string]bool, problems *fault.Problems) {
	if d.Start == nil {
		if len(d.Steps) > 0 {
			problems.Check("definition.start", "is required when there are steps")
		}
		return
	}
	if !known[*d.Start] {
		problems.Check("definition.start", "is not one of the steps")
		return
	}
	if d.cyclic() {
		problems.Check("definition.steps", "the steps form a cycle; every path must end")
		return
	}
	reached := map[string]bool{}
	d.reach(*d.Start, reached)
	for index := range d.Steps {
		if !reached[d.Steps[index].ID] {
			problems.Check(StepPath(index), "is not reachable from the start step")
		}
	}
}

func (d *Definition) reach(id string, reached map[string]bool) {
	if reached[id] {
		return
	}
	reached[id] = true
	for _, next := range d.Step(id).Successors() {
		d.reach(next, reached)
	}
}

func (d *Definition) cyclic() bool {
	open, done := map[string]bool{}, map[string]bool{}
	var returns func(id string) bool
	returns = func(id string) bool {
		if done[id] {
			return false
		}
		if open[id] {
			return true
		}
		open[id] = true
		for _, next := range d.Step(id).Successors() {
			if returns(next) {
				return true
			}
		}
		done[id] = true
		return false
	}
	for index := range d.Steps {
		if returns(d.Steps[index].ID) {
			return true
		}
	}
	return false
}

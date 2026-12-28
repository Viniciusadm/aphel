package dependencies

import (
	"testing"

	"aphel/change"
	"aphel/contracts/workflow"
)

func TestReachesFollowsEveryBranchOnce(t *testing.T) {
	ref := func(id string) change.Ref { return change.Ref{Type: "x", ID: id} }
	graph := map[change.Ref][]change.Ref{ref("a"): {ref("b"), ref("c")}, ref("b"): {ref("d")}, ref("c"): {ref("d")}, ref("d"): {ref("b")}}
	asked := map[change.Ref]int{}
	next := func(from []change.Ref) (map[change.Ref][]change.Ref, error) {
		found := map[change.Ref][]change.Ref{}
		for _, one := range from {
			asked[one]++
			found[one] = graph[one]
		}
		return found, nil
	}
	for wanted, reachable := range map[string]bool{"d": true, "z": false} {
		clear(asked)
		found, err := reaches(ref("a"), ref(wanted), next)
		if err != nil || found != reachable {
			t.Errorf("%s: %v %v", wanted, found, err)
		}
		for one, times := range asked {
			if times != 1 {
				t.Errorf("%v read %d times", one, times)
			}
		}
	}
}

func TestOpenCountsOnlyOpenStages(t *testing.T) {
	open, done := change.Ref{ID: "1"}, change.Ref{ID: "2"}
	stages := map[change.Ref]*workflow.PipelineStage{open: {Kind: workflow.Open}, done: {Kind: workflow.Done}}
	if got := openAmong(stages, []change.Ref{open, done, {ID: "without stage"}}); got != 1 {
		t.Errorf("open: %d", got)
	}
}

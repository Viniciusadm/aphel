package tagging

import (
	"context"

	"aphel/clock"
	"aphel/fault"
)

func tidyParent(written *string, problems *fault.Problems) *string {
	if written == nil || blank(*written) {
		return nil
	}
	id, ok := clock.ParseID(*written)
	if !ok {
		problems.Check("parent_id", "must be the id of a term")
		return nil
	}
	return &id
}

func checkParent(ctx context.Context, tag *Tag, hierarchical bool) error {
	if tag.ParentID == nil {
		return nil
	}
	if !hierarchical {
		return invalidParent("the vocabulary has no hierarchy")
	}
	terms, err := termsOf(ctx, tag.VocabularyID)
	if err != nil {
		return err
	}
	parents := make(map[string]*string, len(terms))
	children := map[string][]string{}
	for _, term := range terms {
		parents[term.ID] = term.ParentID
		if term.ParentID != nil {
			children[*term.ParentID] = append(children[*term.ParentID], term.ID)
		}
	}
	if _, known := parents[*tag.ParentID]; !known {
		return invalidParent("must be a term of the same vocabulary")
	}
	depth := 1
	for above := tag.ParentID; above != nil; above = parents[*above] {
		if *above == tag.ID {
			return invalidParent("cannot be the term itself or one of its descendants")
		}
		if depth++; depth > deepestTerm {
			return tooDeep()
		}
	}
	if depth+levelsBelow(tag.ID, children) > deepestTerm {
		return tooDeep()
	}
	return nil
}

func levelsBelow(id string, children map[string][]string) int {
	deepest := 0
	for _, child := range children[id] {
		deepest = max(deepest, 1+levelsBelow(child, children))
	}
	return deepest
}

func tooDeep() error { return invalidParent("the hierarchy can have at most 8 levels") }

func invalidParent(problem string) error {
	return fault.Field("invalid tag", "parent_id", problem)
}

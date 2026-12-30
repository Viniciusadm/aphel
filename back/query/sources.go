package query

import (
	"context"

	"aphel/module"
)

type ReferenceSet struct {
	Key         string
	Label       string
	Links       string
	ValueColumn string
	Labels      string
}

type SavedFilter struct {
	Type   string
	Filter *Filter
}

type SavedFilters struct {
	Field string
	Find  func(ctx context.Context, id string) (*SavedFilter, error)
}

type Constraint struct {
	Types     []string
	Listing   func(ctx context.Context, plan *Plan) error
	Searching func(ctx context.Context, plan *Plan) error
}

func ReferenceSetOf(ctx context.Context) (*ReferenceSet, error) { return first[*ReferenceSet](ctx) }

func SavedFiltersOf(ctx context.Context) (*SavedFilters, error) { return first[*SavedFilters](ctx) }

func first[T any](ctx context.Context) (none T, err error) {
	declared, err := module.Extensions[T](ctx)
	if err != nil || len(declared) == 0 {
		return none, err
	}
	return declared[0], nil
}

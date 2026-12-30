package aifields

import (
	"context"

	"aphel/module"
	"aphel/record"
)

const (
	Key                = "ai_fields"
	ActorKind          = "ai"
	ActorID            = "ai_fields"
	FillTask           = "ai_fields.fill"
	ExamplesTask       = "ai_fields.examples"
	TrustedCorrections = "ai_fields.trusted_corrections"
	Decided            = "ai_fields.decided"
	FillBlankOnly      = "ai_fields.fill_blank_only"
	OwnReview          = "ai_fields.own_review"
)

type Kind string

const (
	Classify Kind = "classify"
	Extract  Kind = "extract"
	Identify Kind = "identify"
)

func (Kind) Choices() []string { return []string{"classify", "extract", "identify"} }

type Task struct{ Type, Task string }

func TaskOf(ctx context.Context, kind string) (string, error) {
	declared, err := module.Extensions[Task](ctx)
	for _, known := range declared {
		if known.Type == kind {
			return known.Task, nil
		}
	}
	return FillTask, err
}

type Default struct {
	Type         string
	Field        string
	Kind         Kind
	Threshold    int
	Instructions string
}

type Reach struct {
	Skip     bool
	Only     []string
	Narrowed bool
}

func (r Reach) Open() bool { return !r.Skip && !r.Narrowed }

type Scope struct {
	Type  string
	Reach func(ctx context.Context, values record.Values, field string) (Reach, error)
}

func ReachOf(ctx context.Context, kind string, values record.Values, field string) (Reach, error) {
	declared, err := module.Extensions[*Scope](ctx)
	if err != nil {
		return Reach{}, err
	}
	for _, known := range declared {
		if known.Type != kind {
			continue
		}
		if reach, err := known.Reach(ctx, values, field); err != nil || !reach.Open() {
			return reach, err
		}
	}
	return Reach{}, nil
}

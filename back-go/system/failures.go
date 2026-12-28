package system

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/module"
)

const (
	failureDays       = 7
	failuresPerSource = 50
)

type Origin string

const (
	Automation  Origin = "automation"
	Webhook     Origin = "webhook"
	Integration Origin = "integration"
)

type Failure struct {
	Source     Origin  `json:"source"`
	Reference  string  `json:"reference_id"`
	Kind       string  `json:"kind"`
	Error      *string `json:"error"`
	Status     *int    `json:"response_status"`
	OccurredAt string  `json:"occurred_at"`
}

func NewFailure(source Origin, reference, kind string, problem *string, status *int, at time.Time) Failure {
	return Failure{source, reference, kind, shortened(problem), status, precise(at)}
}

type FailureSource func(ctx context.Context, since time.Time, limit int) ([]Failure, error)

type RecentFailures struct {
	Days         int       `json:"window_days"`
	Automations  []Failure `json:"automations"`
	Webhooks     []Failure `json:"webhooks"`
	Integrations []Failure `json:"integrations"`
}

func (r *RecentFailures) Total() int {
	return len(r.Automations) + len(r.Webhooks) + len(r.Integrations)
}

func Failures(ctx context.Context) (*RecentFailures, error) {
	if _, err := administered(ctx); err != nil {
		return nil, err
	}
	sources, err := module.Extensions[FailureSource](ctx)
	if err != nil {
		return nil, err
	}
	found := &RecentFailures{failureDays, []Failure{}, []Failure{}, []Failure{}}
	since := clock.Now().AddDate(0, 0, -failureDays)
	for _, source := range sources {
		failures, err := source(ctx, since, failuresPerSource)
		if err != nil {
			return nil, err
		}
		for _, failure := range failures {
			group := &found.Integrations
			switch failure.Source {
			case Automation:
				group = &found.Automations
			case Webhook:
				group = &found.Webhooks
			}
			*group = append(*group, failure)
		}
	}
	return found, nil
}

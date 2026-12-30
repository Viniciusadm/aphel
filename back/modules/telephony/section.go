package telephony

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
)

const (
	sectionKey = "call_outcomes"
	itemKind   = "call_outcome"
)

type packageOutcome struct {
	_         payload.Strict
	Key       string `json:"key"`
	Name      string `json:"name"`
	Connected bool   `json:"connected,default"`
	System    bool   `json:"system,default,omitempty"`
}

type plannedOutcome struct {
	item    configuration.Item
	outcome *outcome
	created bool
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 95 }

func (section) Export(ctx context.Context) (any, error) {
	stored, err := findOutcomes(ctx, false)
	slices.SortStableFunc(stored, func(left, right outcome) int {
		if left.Position != right.Position {
			return left.Position - right.Position
		}
		return strings.Compare(left.ID, right.ID)
	})
	written := make([]packageOutcome, len(stored))
	for index := range stored {
		written[index] = packageOutcome{Key: stored[index].Key, Name: stored[index].Name, Connected: stored[index].Connected, System: stored[index].System}
	}
	return written, err
}

func (section) Validate(_ context.Context, _ *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[[]packageOutcome](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	var issues []configuration.Issue
	if len(written) > mostOutcomes {
		issues = append(issues, configuration.Issue{Code: "too_many_call_outcomes", Message: "a package can have at most " + strconv.Itoa(mostOutcomes) + " call outcomes"})
	}
	keys := map[string]bool{}
	for index := range written {
		at := strconv.Itoa(index)
		issues = append(issues, configuration.CheckKey(written[index].Key, at+".key", keys)...)
		if length := utf8.RuneCountInString(strings.TrimSpace(written[index].Name)); length == 0 || length > longestOutcome {
			issues = append(issues, configuration.Issue{Path: at + ".name", Code: "invalid_name", Message: "must have 1 to " + strconv.Itoa(longestOutcome) + " characters"})
		}
	}
	return issues, nil
}

func (o *outcome) snapshot() configuration.Snapshot {
	return configuration.Snapshot{{Name: "name", Value: o.Name}, {Name: "connected", Value: o.Connected}, {Name: "active", Value: o.Active}}
}

func reconcile(ctx context.Context, content any, at time.Time) ([]plannedOutcome, error) {
	written, issue := configuration.ParseSection[[]packageOutcome](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	stored, err := findOutcomes(ctx, true)
	if err != nil {
		return nil, err
	}
	known, position := map[string]outcome{}, -1
	for index := range stored {
		known[stored[index].Key], position = stored[index], max(position, stored[index].Position)
	}
	plans := make([]plannedOutcome, len(written))
	for index, entry := range written {
		current, exists := known[entry.Key]
		updated := current
		if !exists {
			position++
			updated = outcome{ID: clock.NewID(), Key: entry.Key, System: entry.System, Position: position, CreatedAt: clock.Moment{Time: at}}
		}
		updated.Name, updated.Connected, updated.Active, updated.UpdatedAt = strings.TrimSpace(entry.Name), entry.Connected, true, clock.Moment{Time: at}
		item := configuration.NewItem(sectionKey, itemKind, entry.Key, updated.Name)
		if exists {
			item = item.Compared(configuration.Diff(current.snapshot(), updated.snapshot()))
		} else {
			item = item.Created(updated.snapshot().New())
		}
		plans[index] = plannedOutcome{item, &updated, !exists}
	}
	return plans, nil
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plans, err := reconcile(ctx, content, time.Unix(0, 0))
	return configuration.ItemsOf(plans, func(plan *plannedOutcome) configuration.Item { return plan.item }), err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	plans, err := reconcile(ctx, run.Content, run.Applied.At)
	for index := range plans {
		plan := &plans[index]
		switch {
		case plan.created:
			err = outcomes.Insert(ctx, tx, plan.outcome)
		case run.Decisions.Executes(&plan.item):
			err = outcomes.Update(ctx, tx, plan.outcome)
		}
		if err != nil {
			return err
		}
		run.Applied.Resolve(outcomeKind, plan.outcome.Key, plan.outcome.ID)
	}
	return err
}

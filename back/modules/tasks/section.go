package tasks

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/tasks"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/tenant"
)

const (
	sectionKey = "task_types"
	itemKind   = "activity_type"
)

type packageType struct {
	_      payload.Strict
	Key    string  `json:"key"`
	Name   string  `json:"name"`
	Icon   *string `json:"icon,omitempty"`
	Color  *string `json:"color,omitempty"`
	System bool    `json:"system,default,omitempty"`
}

type plannedType struct {
	item    configuration.Item
	kind    *activityType
	created bool
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 90 }

func storedTypes(ctx context.Context, withInactive bool) ([]activityType, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return findTypes(ctx, db, withInactive)
}

func (section) Export(ctx context.Context) (any, error) {
	stored, err := storedTypes(ctx, false)
	written := make([]packageType, len(stored))
	slices.SortStableFunc(stored, func(left, right activityType) int {
		if left.Position != right.Position {
			return left.Position - right.Position
		}
		return strings.Compare(left.ID, right.ID)
	})
	for index := range stored {
		known := &stored[index]
		written[index] = packageType{Key: known.Key, Name: known.Name, Icon: known.Icon, Color: known.Color, System: known.System}
	}
	return written, err
}

func (section) Validate(_ context.Context, _ *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[[]packageType](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	var issues []configuration.Issue
	if len(written) > mostTypes {
		issues = append(issues, configuration.Issue{Code: "too_many_task_types", Message: "a package can have at most 100 activity types"})
	}
	keys := map[string]bool{}
	for index := range written {
		entry, at := &written[index], fmt.Sprintf("%d.", index)
		issues = append(issues, configuration.CheckKey(entry.Key, at+"key", keys)...)
		_, problem := tidyName(entry.Name)
		problems := map[string]string{"name": problem}
		if entry.Icon != nil {
			_, problems["icon"] = tidyIcon(*entry.Icon)
		}
		if entry.Color != nil {
			_, problems["color"] = tidyColor(*entry.Color)
		}
		for _, name := range []string{"name", "icon", "color"} {
			if problems[name] != "" {
				issues = append(issues, configuration.Issue{Path: at + name, Code: "invalid_" + name, Message: problems[name]})
			}
		}
	}
	return issues, nil
}

func (t *activityType) snapshot() configuration.Snapshot {
	return configuration.Snapshot{{Name: "name", Value: t.Name}, {Name: "icon", Value: t.Icon}, {Name: "color", Value: t.Color}, {Name: "active", Value: t.Active}}
}

func (p *packageType) onto(kind activityType, at time.Time) *activityType {
	var ignored fault.Problems
	if kind.Name = p.Name; strings.TrimSpace(p.Name) != "" {
		if name, problem := tidyName(p.Name); problem == "" {
			kind.Name = name
		}
	}
	kind.Icon, kind.Color = chosenText(p.Icon, "icon", tidyIcon, &ignored), chosenText(p.Color, "color", tidyColor, &ignored)
	kind.Active, kind.UpdatedAt.Time = true, at
	return &kind
}

func reconcile(ctx context.Context, content any, at time.Time) ([]plannedType, error) {
	written, issue := configuration.ParseSection[[]packageType](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	stored, err := storedTypes(ctx, true)
	if err != nil {
		return nil, err
	}
	position := -1
	for index := range stored {
		position = max(position, stored[index].Position)
	}
	plans := make([]plannedType, len(written))
	for index := range written {
		entry := &written[index]
		place := slices.IndexFunc(stored, func(known activityType) bool { return known.Key == entry.Key })
		plan := plannedType{created: place < 0}
		if plan.created {
			position++
			plan.kind = entry.onto(activityType{ID: clock.NewID(), Key: entry.Key, System: entry.System, Position: position, CreatedAt: clock.Moment{Time: at}}, at)
			plan.item = configuration.NewItem(sectionKey, itemKind, entry.Key, plan.kind.Name).Created(plan.kind.snapshot().New())
		} else {
			plan.kind = entry.onto(stored[place], at)
			plan.item = configuration.NewItem(sectionKey, itemKind, entry.Key, plan.kind.Name).Compared(configuration.Diff(stored[place].snapshot(), plan.kind.snapshot()))
		}
		plans[index] = plan
	}
	return plans, nil
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plans, err := reconcile(ctx, content, time.Unix(0, 0))
	return configuration.ItemsOf(plans, func(plan *plannedType) configuration.Item { return plan.item }), err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	plans, err := reconcile(ctx, run.Content, run.Applied.At)
	if err != nil {
		return err
	}
	for index := range plans {
		plan := &plans[index]
		switch {
		case plan.created:
			err = keyTaken(activityTypes.Insert(ctx, tx, plan.kind))
		case run.Decisions.Executes(&plan.item):
			err = activityTypes.Update(ctx, tx, plan.kind)
		}
		if err != nil {
			return err
		}
		run.Applied.Resolve(tasks.ActivityType, plan.kind.Key, plan.kind.ID)
	}
	return nil
}

func packageKeys(whole *configuration.Package) []string {
	written, _ := configuration.ParseSection[[]packageType](whole.Sections[sectionKey])
	keys := make([]string, len(written))
	for index := range written {
		keys[index] = written[index].Key
	}
	return keys
}

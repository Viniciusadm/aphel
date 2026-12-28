package notifications

import (
	"cmp"
	"context"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/notifications"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	subjectTrait = "notifications.subject"
	mostDueTasks = 5000
)

type directory struct{}

func reader(ctx context.Context, userID string) (context.Context, bool, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, false, err
	}
	scope, err := app.LoadScope(ctx, userID)
	if err != nil || scope == nil {
		return nil, false, err
	}
	return access.With(ctx, scope), true, nil
}

func (directory) VisibleTitle(ctx context.Context, userID string, subject change.Ref) (*string, error) {
	ctx, known, err := reader(ctx, userID)
	if err != nil || !known {
		return nil, err
	}
	labels, err := records.Labels(ctx, subject.Type, []string{subject.ID})
	if err != nil {
		return nil, err
	}
	label, visible := labels[subject.ID]
	if !visible {
		return nil, nil
	}
	if title := label.Display(); title != nil {
		return title, nil
	}
	return &subject.ID, nil
}

func (directory) Recipient(ctx context.Context, userID string) (*notifications.Recipient, error) {
	return findRecipient(ctx, userID)
}

func (directory) RecordSummary(ctx context.Context, subject change.Ref) (*notifications.RecordSummary, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity := registry.Find(subject.Type)
	if entity == nil || !entity.Has(subjectTrait) {
		return nil, nil
	}
	title := entity.Field(entity.Title)
	if title == nil {
		return nil, nil
	}
	return findSummary(ctx, entity, title.StoredIn(), subject.ID)
}

func (directory) CanRead(ctx context.Context, userID string, subject change.Ref) (bool, error) {
	ctx, known, err := reader(ctx, userID)
	if err != nil || !known {
		return false, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return false, err
	}
	entity := registry.Find(subject.Type)
	if entity == nil {
		return false, nil
	}
	return readable(ctx, entity, subject.ID)
}

func readable(ctx context.Context, entity *record.Entity, id string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := records.Reachable(ctx, db, entity, entity.Read, id, "")
	if fault.Forbids(err) {
		return false, nil
	}
	return found, err
}

func (directory) Followers(ctx context.Context, subject change.Ref) ([]string, error) {
	source, found, err := module.Provider[notifications.FollowerSource](ctx)
	if err != nil || !found {
		return nil, err
	}
	return source(ctx, subject)
}

func (directory) Zone(ctx context.Context) (*time.Location, error) { return query.Zone(ctx) }

func (directory) UserZone(ctx context.Context, userID string) (*time.Location, error) {
	name, err := findUserZone(ctx, userID)
	if err != nil {
		return nil, err
	}
	if name != "" {
		if zone, err := time.LoadLocation(name); err == nil {
			return zone, nil
		}
	}
	return query.Zone(ctx)
}

func (directory) TokenOwner(ctx context.Context, tokenID string) (*string, error) {
	return findTokenOwner(ctx, tokenID)
}

func (directory) OpenTasksDue(ctx context.Context, ownerID *string, from, to time.Time) ([]notifications.DueTask, error) {
	sources, err := module.Extensions[notifications.DigestSource](ctx)
	if err != nil {
		return nil, err
	}
	var tasks []notifications.DueTask
	for _, source := range sources {
		found, err := source(ctx, ownerID, from, to, mostDueTasks)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, found...)
	}
	slices.SortFunc(tasks, func(left, right notifications.DueTask) int {
		return cmp.Or(left.DueAt.Compare(right.DueAt), cmp.Compare(left.ID, right.ID))
	})
	return tasks[:min(len(tasks), mostDueTasks)], nil
}

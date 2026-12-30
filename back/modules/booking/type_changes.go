package booking

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
)

func freeSlug(ctx context.Context, name string) (string, error) {
	base := slugify(name)
	if len(base) < leastSlug {
		base = usualSlug
	}
	candidate := base
	for attempt := range slugAttempts + 1 {
		if attempt > 0 {
			candidate = base + "-" + randomSuffix()
		}
		if !validSlug(candidate) {
			continue
		}
		used, err := slugUsed(ctx, candidate, "")
		if err != nil || !used {
			return candidate, err
		}
	}
	return "", slugTaken()
}

func checkSlug(ctx context.Context, slug, except string) error {
	used, err := slugUsed(ctx, slug, except)
	if err == nil && used {
		err = slugTaken()
	}
	return err
}

func (t *meetingType) record(ctx context.Context, tx *database.Tx, event string, changes []change.Field) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: typeRecord, ID: t.ID}, Type: event,
		Payload: map[string]any{"slug": t.Slug, "name": t.Name, "owner_id": t.OwnerID}, Changes: changes,
	})
}

func written(err error) error {
	if database.Duplicated(err) {
		return slugTaken()
	}
	return err
}

func createType(ctx context.Context, request *typeRequest) (*typeView, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(canManage); err != nil {
		return nil, err
	}
	request.Slug = trimmed(request.Slug)
	created := &meetingType{
		ID: clock.NewID(), OwnerID: scope.UserID, Duration: usualDuration, Interval: usualInterval, Location: nowhere, Questions: []question{}, Protected: true, Active: true,
	}
	var c checking
	if request.Name == nil {
		c.Check("name", "is required")
	}
	c.naming(request, created)
	if err := c.linked(ctx, request, created); err != nil {
		return nil, err
	}
	c.details(request, created)
	if err := c.Failure(invalidSettings); err != nil {
		return nil, err
	}
	if request.Slug != nil {
		err = checkSlug(ctx, created.Slug, "")
	} else {
		created.Slug, err = freeSlug(ctx, created.Name)
	}
	if err != nil {
		return nil, err
	}
	owner, err := findHost(ctx, scope.UserID)
	if err != nil {
		return nil, err
	}
	created.owner = owner.name
	typeRows.Touch(created, clock.Now(), true)
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if !owner.agenda.configured {
			if err := owner.store(ctx, tx, nil); err != nil {
				return err
			}
		}
		if err := typeRows.Insert(ctx, tx, created); err != nil {
			return written(err)
		}
		return created.record(ctx, tx, eventTypeCreated, typeRows.Changes(nil, created))
	})
	if err != nil {
		return nil, err
	}
	return created.view(), nil
}

func updateType(ctx context.Context, id string, expected *time.Time, request *typeRequest) (*typeView, error) {
	current, err := visibleType(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	updated := *current
	var c checking
	c.naming(request, &updated)
	c.details(request, &updated)
	if err := c.linked(ctx, request, &updated); err != nil {
		return nil, err
	}
	if err := c.Failure(invalidSettings); err != nil {
		return nil, err
	}
	if updated.Slug != current.Slug {
		if err := checkSlug(ctx, updated.Slug, current.ID); err != nil {
			return nil, err
		}
	}
	changes := typeRows.Changes(current, &updated)
	if len(changes) > 0 {
		typeRows.Touch(&updated, clock.Now(), false)
		if err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
			if err := typeRows.Update(ctx, tx, &updated); err != nil {
				return written(err)
			}
			return updated.record(ctx, tx, eventTypeUpdated, changes)
		}); err != nil {
			return nil, err
		}
	}
	if updated.ruleLabel != "" {
		return updated.view(), nil
	}
	return one(ctx, &updated)
}

func deleteType(ctx context.Context, id string) error {
	current, err := visibleType(ctx, id)
	if err != nil {
		return err
	}
	return transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := typeRows.Delete(ctx, tx, current); err != nil {
			return err
		}
		return current.record(ctx, tx, eventTypeDeleted, typeRows.Changes(current, nil))
	})
}

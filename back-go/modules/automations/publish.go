package automations

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
)

const codeNotPublished = "automation_not_published"

func publish(ctx context.Context, id string, expected *time.Time) (*Automation, error) {
	current, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	problems, err := validate(ctx, current, true)
	if err != nil {
		return nil, err
	}
	if err := invalid(problems); err != nil {
		return nil, err
	}
	updated, err := current.edited(ctx)
	if err != nil {
		return nil, err
	}
	updated.Version, updated.Status = current.Version+1, active
	added := &version{
		ID: clock.NewID(), AutomationID: updated.ID, Number: updated.Version, Name: updated.Name, RecordType: updated.RecordType,
		TriggerType: updated.Trigger.Type, Trigger: updated.Trigger, Definition: updated.Definition,
		PublishedBy: updated.UpdatedBy, PublishedAt: updated.UpdatedAt,
	}
	changes := []change.Field{{Field: "version", Old: current.Version, New: updated.Version}, {Field: "status", Old: current.Status, New: updated.Status}}
	return updated, updated.save(ctx, "published", changes, func(ctx context.Context, tx *database.Tx) error {
		if err := versionRows.Insert(ctx, tx, added); err != nil {
			return err
		}
		if err := automationRows.Update(ctx, tx, updated); err != nil || !updated.Definition.Behaviour().OnPublish {
			return err
		}
		_, err := waiting{automationID: updated.ID}.cancel(ctx, tx, versionPublished, updated.UpdatedAt.Time)
		return err
	})
}

func activate(ctx context.Context, id string) (*Automation, error) {
	return turn(ctx, id, active, "activated")
}

func pause(ctx context.Context, id string) (*Automation, error) {
	return turn(ctx, id, paused, "paused")
}

func turn(ctx context.Context, id string, status Status, verb string) (*Automation, error) {
	current, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	if current.Version == 0 {
		return nil, fault.New(fault.Conflict, codeNotPublished, "publish the automation before activating or pausing it")
	}
	if current.Status == status {
		return current, nil
	}
	updated, err := current.edited(ctx)
	if err != nil {
		return nil, err
	}
	updated.Status = status
	cancels := false
	if status == paused {
		live, err := findVersion(ctx, current.ID, current.Version)
		if err != nil {
			return nil, err
		}
		cancels = live == nil || live.Definition.Behaviour().OnPause
	}
	changes := []change.Field{{Field: "status", Old: current.Status, New: status}}
	return updated, updated.save(ctx, verb, changes, func(ctx context.Context, tx *database.Tx) error {
		if err := automationRows.Update(ctx, tx, updated); err != nil || !cancels {
			return err
		}
		_, err := waiting{automationID: updated.ID}.cancel(ctx, tx, automationPaused, updated.UpdatedAt.Time)
		return err
	})
}

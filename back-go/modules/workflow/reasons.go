package workflow

import (
	"context"
	"fmt"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/workflow"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/organization"
)

type CreateReasonRequest struct {
	Name string `json:"name"`
}

type UpdateReasonRequest struct {
	Name   *string `json:"name"`
	Active *bool   `json:"is_active"`
}

func findReason(ctx context.Context, written string) (*contract.Reason, error) {
	id, err := parsed(written, reasonMissing())
	if err != nil {
		return nil, err
	}
	reason, err := reasonByID(ctx, id)
	if err == nil && reason == nil {
		err = reasonMissing()
	}
	return reason, err
}

func showReason(ctx context.Context, id string) (*contract.Reason, error) {
	if _, err := requireReader(ctx); err != nil {
		return nil, err
	}
	return findReason(ctx, id)
}

func listReasons(ctx context.Context, inactive bool, search *string) ([]contract.Reason, error) {
	if _, err := requireReader(ctx); err != nil {
		return nil, err
	}
	known, err := allReasons(ctx)
	return slices.DeleteFunc(known, func(reason contract.Reason) bool {
		return !inactive && !reason.Active || !matches(reason.Name, search)
	}), err
}

func reasonName(written string) (string, error) {
	name, ok := tidyName(written)
	if !ok {
		return "", fault.Field(invalidReason, "name", nameProblem)
	}
	return name, nil
}

func createReason(ctx context.Context, request CreateReasonRequest) (*contract.Reason, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	name, err := reasonName(request.Name)
	if err != nil {
		return nil, err
	}
	known, err := allReasons(ctx)
	if err != nil {
		return nil, err
	}
	if len(known) >= mostReasons {
		return nil, fault.Field(invalidReason, "name", fmt.Sprintf("the organization can have at most %d lost reasons", mostReasons))
	}
	reason := &contract.Reason{ID: clock.NewID(), Name: name, Active: true}
	for _, other := range known {
		reason.Position = max(reason.Position, other.Position+1)
	}
	return reason, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		reasons.Touch(reason, clock.Now(), true)
		if err := reasons.Insert(ctx, tx, reason); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: reasonRef(reason.ID), Type: "lost_reason.created", Payload: map[string]any{"name": reason.Name}, Changes: reasons.Changes(nil, reason),
		})
	})
}

func updateReason(ctx context.Context, id string, expected *time.Time, request UpdateReasonRequest) (*contract.Reason, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := findReason(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	updated := *current
	if request.Name != nil {
		if updated.Name, err = reasonName(*request.Name); err != nil {
			return nil, err
		}
	}
	if request.Active != nil {
		updated.Active = *request.Active
	}
	if current.Active && !updated.Active {
		if err := checkOthersActive(ctx, current.ID); err != nil {
			return nil, err
		}
	}
	changes := reasons.Changes(current, &updated)
	if len(changes) == 0 {
		return current, nil
	}
	return &updated, transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		reasons.Touch(&updated, clock.Now(), false)
		if err := reasons.Update(ctx, tx, &updated); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: reasonRef(updated.ID), Type: "lost_reason.updated", Changes: changes, Payload: map[string]any{"name": updated.Name, "is_active": updated.Active},
		})
	})
}

func checkOthersActive(ctx context.Context, id string) error {
	known, err := allReasons(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(known, func(reason contract.Reason) bool { return reason.Active && reason.ID != id }) {
		return nil
	}
	return fault.New(fault.Conflict, codeLastReason, "at least one lost reason must stay active")
}

func reorderReasons(ctx context.Context, request OrderRequest) ([]contract.Reason, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	known, err := allReasons(ctx)
	if err != nil {
		return nil, err
	}
	if err := applyOrder(ctx, ordering{
		table: "lost_reasons", written: request.IDs, record: organization.Ref(), event: "lost_reason.reordered", payload: "lost_reason_ids", field: "lost_reason_order",
		current: idsOf(known, func(reason *contract.Reason) string { return reason.ID }),
	}); err != nil {
		return nil, err
	}
	return allReasons(ctx)
}

package booking

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/tenant"
	"aphel/worktime"
)

type availabilityRequest struct {
	_        payload.Strict
	Timezone *string                      `json:"timezone"`
	Weekly   *[]worktime.WeeklyHoursEntry `json:"weekly_hours"`
	Notice   *uint32                      `json:"min_notice_minutes"`
	PerDay   payload.Optional[uint32]     `json:"max_per_day"`
	Before   *uint32                      `json:"buffer_before_minutes"`
	After    *uint32                      `json:"buffer_after_minutes"`
	Horizon  *uint32                      `json:"horizon_days"`
}

type availabilityView struct {
	UserID     string                      `json:"user_id"`
	Timezone   string                      `json:"timezone"`
	Weekly     []worktime.WeeklyHoursEntry `json:"weekly_hours"`
	Notice     uint32                      `json:"min_notice_minutes"`
	PerDay     *uint32                     `json:"max_per_day"`
	Before     uint32                      `json:"buffer_before_minutes"`
	After      uint32                      `json:"buffer_after_minutes"`
	Horizon    uint32                      `json:"horizon_days"`
	Configured bool                        `json:"configured"`
	UpdatedAt  *string                     `json:"updated_at"`
}

func (h *host) availability() *availabilityView {
	known := &h.agenda
	return &availabilityView{
		h.id, known.zone.String(), worktime.Entries(known.weekly), known.notice, known.perDay, known.before, known.after, known.horizon, known.configured, clock.OptionalText(known.updatedAt),
	}
}

func visibility(ctx context.Context) (access.Visibility, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return access.Visibility{}, err
	}
	return scope.Visible(canManage)
}

func managed(ctx context.Context, written *string) (*host, error) {
	visible, err := visibility(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	id := trimmed(written)
	if id == nil || *id == scope.UserID {
		return findHost(ctx, scope.UserID)
	}
	found, err := findHosts(ctx, []string{*id}, visible)
	if err != nil {
		return nil, err
	}
	for _, known := range found {
		if known.active {
			return known, nil
		}
	}
	return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "you cannot manage the booking settings of this user")
}

func availabilityOf(ctx context.Context, user *string) (*availabilityView, error) {
	found, err := managed(ctx, user)
	if err != nil {
		return nil, err
	}
	return found.availability(), nil
}

func (h *host) store(ctx context.Context, tx *database.Tx, before any) error {
	now := clock.Now()
	h.agenda.configured, h.agenda.updatedAt = true, &now
	changes, err := change.Between(before, h.agenda.snapshot())
	if err != nil {
		return err
	}
	if err := h.agenda.save(ctx, tx, h.id, now); err != nil {
		return err
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: agendaRecord, ID: h.id}, Type: eventAvailability, Payload: map[string]any{"user_id": h.id}, Changes: changes,
	})
}

func transaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func saveAvailability(ctx context.Context, user *string, expected *time.Time, request *availabilityRequest) (*availabilityView, error) {
	found, err := managed(ctx, user)
	if err != nil {
		return nil, err
	}
	if known := found.agenda.updatedAt; known != nil {
		if err := crud.CheckVersion(expected, *known); err != nil {
			return nil, err
		}
	}
	before := found.agenda.snapshot()
	if err := request.apply(&found.agenda); err != nil {
		return nil, err
	}
	if err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return found.store(ctx, tx, before) }); err != nil {
		return nil, err
	}
	return found.availability(), nil
}

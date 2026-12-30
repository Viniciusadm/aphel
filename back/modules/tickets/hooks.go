package tickets

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/agents"
	"aphel/contracts/dependencies"
	"aphel/contracts/tickets"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/record"
)

const (
	codeInternal     = "ticket_internal_without_company"
	codeParentLocked = "ticket_parent_locked"
	codeParentClosed = "ticket_parent_closed"
)

var hooks = &record.Hooks{Priority: module.UsualPriority, Types: []string{tickets.Ticket}, Saving: prepare, Validating: validate, Saved: announce}

func prepare(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	values, creating := draft.Values, draft.Mode == record.Creating
	if values[desk.NoReply] == nil {
		values[desk.NoReply] = false
	}
	subject := draft.Record.ID
	if creating {
		subject = desk.ID(values, parent)
	}
	stored, err := standingOf(ctx, tx, subject)
	if err != nil {
		return err
	}
	if err := settleKind(ctx, draft, stored); err != nil {
		return err
	}
	if creating {
		return open(ctx, tx, values, stored)
	}
	return follow(ctx, draft, stored)
}

func settleKind(ctx context.Context, draft *record.Draft, stored *standing) error {
	values, creating := draft.Values, draft.Mode == record.Creating
	current := tickets.Request
	if stored != nil {
		current = stored.kind
	}
	kind, written := values["kind"].(string)
	if !written {
		kind = current
	}
	values["kind"] = kind
	if kind != tickets.Internal {
		if !creating && current == tickets.Internal {
			values[desk.NoReply] = false
		}
		return nil
	}
	kept := &standing{}
	if !creating && current != tickets.Internal && stored != nil {
		kept = stored
	}
	for _, party := range []struct {
		field  string
		before *string
	}{{company, kept.company}, {person, kept.person}} {
		if given, chosen := values[party.field].(string); chosen && (party.before == nil || *party.before != given) {
			return desk.Refused(codeInternal, "an internal ticket has no company and no requester", party.field, "make it a customer ticket before choosing who it is for")
		}
		values[party.field] = nil
	}
	values[desk.NoReply] = true
	if !creating || values[service] != nil || values[team] != nil {
		return nil
	}
	return onlyInternalTeam(ctx, values)
}

func onlyInternalTeam(ctx context.Context, values record.Values) error {
	serving, err := desk.Serving(ctx, true)
	chosen := ""
	for index := range serving {
		known := &serving[index]
		if known.Serves(false) || known.TeamID == nil {
			continue
		}
		if chosen != "" && chosen != *known.TeamID {
			return err
		}
		chosen = *known.TeamID
	}
	if chosen != "" {
		values[team] = chosen
	}
	return err
}

func open(ctx context.Context, tx *database.Tx, values record.Values, above *standing) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	_, written := values[company]
	if values[company] == nil && !(scope.IsSystem() && written) {
		if err := fillCompany(ctx, values); err != nil {
			return err
		}
	}
	number, err := nextNumber(ctx, tx)
	if err != nil {
		return err
	}
	chosen, err := desk.ServiceOf(ctx, desk.ID(values, service))
	if err != nil {
		return err
	}
	values["number"], values["reopened_count"] = number, int64(0)
	if !scope.IsSystem() {
		values["created_by"] = scope.UserID
	}
	otherwise := func(field string, value any) {
		if values[field] == nil {
			values[field] = value
		}
	}
	otherwise("channel", tickets.Internal)
	if chosen != nil {
		if chosen.TeamID != nil {
			otherwise(team, *chosen.TeamID)
		}
		otherwise("priority", chosen.Priority)
	}
	otherwise("priority", record.Normal)
	if above != nil && !above.deleted {
		values["root_id"] = desk.ID(values, parent)
		if above.root != nil {
			values["root_id"] = *above.root
		}
	}
	return nil
}

func fillCompany(ctx context.Context, values record.Values) error {
	only, err := desk.OnlyCompanyOf(desk.AsSystem(ctx), desk.ID(values, person))
	if only != "" {
		values[company] = only
	}
	return err
}

func follow(ctx context.Context, draft *record.Draft, stored *standing) error {
	if stored == nil {
		return nil
	}
	values := draft.Values
	requester := desk.ID(values, person)
	if requester != "" && values[company] == nil && stored.company == nil && (stored.person == nil || *stored.person != requester) {
		if err := fillCompany(ctx, values); err != nil {
			return err
		}
	}
	if values[team] != nil || stored.team != nil || draft.Before != nil && draft.Before.Values[service] == values[service] {
		return nil
	}
	chosen, err := desk.ServiceOf(ctx, desk.ID(values, service))
	if chosen != nil && chosen.TeamID != nil {
		values[team] = *chosen.TeamID
	}
	return err
}

func validate(ctx context.Context, _ *database.Tx, write *record.Write) error {
	if write.Mode == record.Updating {
		if write.Changed(parent) != nil {
			return desk.Refused(codeParentLocked, "the parent of a ticket cannot change", parent, "open a new sub-ticket instead of moving this one")
		}
		return nil
	}
	above := desk.ID(write.Values, parent)
	if above == "" {
		return nil
	}
	stage, _, err := desk.StageOf(ctx, above)
	if err == nil && stage != nil && stage.Kind != workflow.Open {
		err = desk.Refused(codeParentClosed, "sub-tickets can only be opened from an open ticket", parent, "reopen the parent ticket before opening a sub-ticket")
	}
	return err
}

func announce(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if write.Mode == record.Creating {
		if err := dependOnChild(ctx, tx, write); err != nil {
			return err
		}
	} else if changed := write.Changed(company); changed != nil && changed.Old == nil && changed.New != nil {
		if err := change.Publish(ctx, tx, change.Mutation{Type: agents.StartRequested, Record: &write.Record, Payload: map[string]any{}}); err != nil {
			return err
		}
	}
	return announceStage(ctx, tx, write)
}

func dependOnChild(ctx context.Context, tx *database.Tx, write *record.Write) error {
	above := desk.ID(write.Values, parent)
	writer, found, err := module.Provider[dependencies.Writer](ctx)
	if err != nil || !found || above == "" {
		return err
	}
	return writer.Add(ctx, tx, desk.Ref(above), write.Record)
}

func reached(from, to workflow.Kind) (mark, string) {
	switch {
	case to == workflow.Done && from != workflow.Done:
		return markResolved, tickets.Resolved
	case to == workflow.Canceled && from != workflow.Canceled:
		return markCanceled, tickets.Canceled
	case to == workflow.Open && (from == workflow.Done || from == workflow.Canceled):
		return markReopened, tickets.Reopened
	}
	return "", ""
}

func announceStage(ctx context.Context, tx *database.Tx, write *record.Write) error {
	moved := workflow.ChangeOf(write)
	if moved == nil {
		return nil
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return err
	}
	kinds := map[string]workflow.Kind{}
	for _, id := range []string{moved.To, moved.From} {
		if id == "" {
			continue
		}
		stage, err := catalog.Stage(ctx, id)
		if err != nil {
			return err
		}
		if stage != nil {
			kinds[id] = stage.Kind
		}
	}
	mark, event := reached(kinds[moved.From], kinds[moved.To])
	if event == "" {
		return nil
	}
	if err := markStage(ctx, tx, write.Record.ID, mark, clock.Now()); err != nil {
		return err
	}
	return change.Publish(ctx, tx, change.Mutation{Type: event, Record: &write.Record, Payload: map[string]any{
		"from_stage_id": desk.Pointer(moved.From), "stage_id": desk.Pointer(moved.To),
	}})
}

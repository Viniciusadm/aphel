package messaging

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/fault"
	"aphel/mailtext"
	"aphel/payload"
)

const (
	undoTime      = 10 * time.Minute
	longestReason = 500
)

type TransferRequest struct {
	_         payload.Strict
	ChannelID payload.UUID `json:"channel_id"`
	Reason    *string      `json:"reason"`
}

type TransferResult struct {
	Channel   reference    `json:"channel"`
	Visible   bool         `json:"visible"`
	UndoUntil clock.Moment `json:"undo_until"`
}

func transferable(known []*channel) []*channel {
	return slices.DeleteFunc(slices.Clone(known), func(one *channel) bool { return !one.active || one.enabled == nil || !one.enabled.References })
}

func transferTargets(ctx context.Context) ([]reference, error) {
	if err := access.Require(ctx, canReply); err != nil {
		return nil, err
	}
	known, err := allChannels(ctx)
	if err != nil {
		return nil, err
	}
	targets := []reference{}
	for _, one := range transferable(known) {
		targets = append(targets, one.reference())
	}
	return targets, nil
}

func transferInfo(ctx context.Context, conversationID string) (*TransferInfo, error) {
	last, err := latestTransfer(ctx, conversationID)
	if err != nil || last == nil {
		return nil, err
	}
	first, err := firstChannelOf(ctx, conversationID)
	if err != nil || first == "" {
		return nil, err
	}
	found, err := findChannel(ctx, first)
	if err != nil || found == nil {
		return nil, err
	}
	return &TransferInfo{found.reference(), last.reason, last.movedBy, clock.Moment{Time: last.movedAt}}, nil
}

type move struct {
	*transfer
	from, to *channel
	assignee *string
	undone   bool
	teams    map[string][]string
	notified []string
}

func (m *move) load(ctx context.Context) (err error) {
	if m.from, err = requireChannel(ctx, m.transfer.from); err != nil {
		return err
	}
	m.to, err = requireChannel(ctx, m.transfer.to)
	return err
}

func (m *move) apply(ctx context.Context, tx *database.Tx, found *conversation) error {
	before := found.assignee
	found.channelID, found.assignee = m.to.id, m.assignee
	if err := moveConversation(ctx, tx, found); err != nil {
		return err
	}
	var team *string
	if teams := m.teams[m.to.id]; len(teams) > 0 {
		team = &teams[0]
	}
	payload, reason := found.payload(), m.reason
	if m.undone {
		reason = nil
	}
	for key, value := range map[string]any{
		"transfer_id": m.id, "undone": m.undone, "from_channel_id": m.from.id, "from_name": m.from.name, "to_name": m.to.name,
		"from_team_ids": append([]string{}, m.teams[m.from.id]...), "team_id": team, "reason": reason, "subject": found.subject, "notify_user_ids": append([]string{}, m.notified...),
	} {
		payload[key] = value
	}
	changes := []change.Field{found.identity(), {Field: "channel_id", Old: m.from.id, New: m.to.id}}
	if !same(before, m.assignee) {
		changes = append(changes, change.Field{Field: "assignee_user_id", Old: before, New: m.assignee})
	}
	if reason != nil {
		changes = append(changes, change.Field{Field: "reason", New: *reason})
	}
	return found.announce(ctx, tx, messaging.EventTransferred, payload, changes...)
}

func (m *move) chooseAssignee(ctx context.Context) error {
	if m.previousAssignee == nil {
		return nil
	}
	scope, err := scopeOf(ctx, *m.previousAssignee)
	if err != nil || scope == nil || !scope.Has(canView) {
		return err
	}
	allowed, err := reachOf(scope, canView)
	if err == nil && allowed.covers(m.teams[m.to.id]) {
		m.assignee = m.previousAssignee
	}
	return err
}

func (m *move) choosePeople(ctx context.Context) error {
	if teams := m.teams[m.to.id]; len(teams) > 0 {
		members, err := membersOfTeam(ctx, teams[0])
		if err != nil {
			return err
		}
		for _, member := range members {
			scope, err := scopeOf(ctx, member)
			if err != nil {
				return err
			}
			if scope != nil && scope.Has(canView) {
				m.notified = append(m.notified, member)
			}
		}
	}
	return m.chooseAssignee(ctx)
}

func immovable(problem string) error {
	return refused(codeInvalidTransfer, "the conversation cannot be transferred to this channel", fault.Violation{Field: "channel_id", Message: problem})
}

func (m *move) check() error {
	switch {
	case m.from.id == m.to.id:
		return immovable("a conversa já está nesta caixa")
	case !m.from.threaded():
		return immovable("só conversas de e-mail podem mudar de caixa")
	case len(transferable([]*channel{m.to})) == 0:
		return immovable("escolha uma caixa de e-mail ativa")
	}
	return nil
}

func transferConversation(ctx context.Context, id string, request TransferRequest) (*TransferResult, error) {
	current, err := reachable(ctx, canReply, id)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	moving := &move{transfer: &transfer{
		id: clock.NewID(), conversationID: current.id, from: current.channelID, to: string(request.ChannelID), previousAssignee: current.assignee, movedAt: clock.Now(),
		reason: optional(mailtext.Truncate(strings.TrimSpace(textOr(request.Reason)), longestReason)), movedBy: optional(scope.UserID),
	}}
	if err := moving.load(ctx); err != nil {
		return nil, err
	}
	if err := moving.check(); err != nil {
		return nil, err
	}
	if moving.teams, err = teamsByChannel(ctx, moving.from.id, moving.to.id); err != nil {
		return nil, err
	}
	if err := moving.choosePeople(ctx); err != nil {
		return nil, err
	}
	var moved *conversation
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) (err error) {
		if moved, err = lockedConversation(ctx, tx, current.id); err != nil {
			return err
		}
		if moved == nil {
			return noConversation()
		}
		if moved.channelID != moving.from.id || !same(moved.assignee, current.assignee) {
			return fault.New(fault.Conflict, "", "the conversation changed, try again")
		}
		if err := insertTransfer(ctx, tx, moving.transfer); err != nil {
			return err
		}
		return moving.apply(ctx, tx, moved)
	})
	if err != nil {
		return nil, err
	}
	result := &TransferResult{Channel: moving.to.reference(), UndoUntil: clock.Moment{Time: moving.movedAt.Add(undoTime)}}
	if scope.Has(canView) {
		allowed, err := reachOf(scope, canView)
		if err != nil {
			return nil, err
		}
		if result.Visible, err = allowed.includes(ctx, moved); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func undoTransfer(ctx context.Context, written string) (*TransferResult, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(canReply); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, noConversation()
	}
	unavailable := fault.New(fault.Conflict, codeUndoUnavailable, "this transfer can no longer be undone")
	last, err := latestTransfer(ctx, id)
	if err != nil {
		return nil, err
	}
	if last == nil || last.movedBy == nil || *last.movedBy != scope.UserID || !last.movedAt.Add(undoTime).After(clock.Now()) {
		return nil, unavailable
	}
	back := &move{transfer: &transfer{id: last.id, from: last.to, to: last.from}, assignee: last.previousAssignee, undone: true}
	if err := back.load(ctx); err != nil {
		return nil, err
	}
	if back.teams, err = teamsByChannel(ctx, back.from.id, back.to.id); err != nil {
		return nil, err
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		found, err := lockedConversation(ctx, tx, id)
		if err != nil {
			return err
		}
		if found == nil {
			return noConversation()
		}
		if found.channelID != back.from.id {
			return unavailable
		}
		undone, err := markUndone(ctx, tx, last, clock.Now())
		if err != nil {
			return err
		}
		if !undone {
			return unavailable
		}
		return back.apply(ctx, tx, found)
	})
	if err != nil {
		return nil, err
	}
	return &TransferResult{Channel: back.to.reference(), Visible: true, UndoUntil: clock.Moment{Time: last.movedAt}}, nil
}

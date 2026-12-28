package bots

import (
	"context"
	"log/slog"
	"math"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/channels"
	"aphel/clock"
	"aphel/contracts/agents"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/module"
	"aphel/text"
)

const (
	transcriptLines = 40
	longestNote     = 480
	longestInput    = 2_000

	started       = "start"
	chosen        = "choice"
	askedPerson   = "asked_person"
	talked        = "agent"
	misunderstood = "not_understood"
)

type inbound struct {
	conversation string
	message      string
	body         string
	optionID     string
}

type turn struct {
	inbox      messaging.Conversations
	info       *messaging.Conversation
	flow       *flow
	session    *session
	said       *inbound
	outgoing   []outgoing
	openTicket bool
	summary    string
}

func inboxOf(ctx context.Context) (messaging.Conversations, error) {
	return module.Require[messaging.Conversations](ctx, "messaging_unavailable", "messaging is unavailable")
}

func partyOf(info *messaging.Conversation) *change.Ref {
	for _, kind := range []string{crm.Contact, crm.Company} {
		for index := range info.Links {
			if info.Links[index].Type == kind {
				return &info.Links[index]
			}
		}
	}
	return nil
}

func acting(ctx context.Context, id string) context.Context {
	return access.With(ctx, access.System().ActingAs(actorKind, id))
}

func flowFor(ctx context.Context, current *session, channel string) (*flow, error) {
	if current != nil {
		return findFlow(ctx, current.FlowID)
	}
	known, err := allFlows(ctx)
	for index := range known {
		if known[index].serves(channel) {
			return &known[index], err
		}
	}
	return nil, err
}

func receive(ctx context.Context, said *inbound) error {
	inbox, err := inboxOf(ctx)
	if err != nil {
		return err
	}
	info, err := inbox.Conversation(ctx, said.conversation)
	if err != nil || info == nil || info.Handler == nil || *info.Handler != key {
		return err
	}
	var taken *turn
	orphan := false
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if done, err := answered(ctx, tx, said.message); err != nil || done {
			return err
		}
		current, err := activeSession(ctx, tx, info.ID)
		if err != nil {
			return err
		}
		followed, err := flowFor(ctx, current, info.ChannelID)
		if orphan = err == nil && followed == nil; err != nil || orphan {
			return err
		}
		taken = &turn{inbox: inbox, info: info, flow: followed, session: current, said: said}
		return taken.take(acting(ctx, followed.ID), tx)
	})
	switch {
	case err != nil:
		return err
	case orphan:
		_, err = inbox.Release(ctx, info.ID, key, false)
		return err
	case taken == nil:
		return nil
	}
	return taken.deliver(acting(ctx, taken.flow.ID))
}

func (t *turn) take(ctx context.Context, tx *database.Tx) error {
	now, isNew := clock.Now(), t.session == nil
	kind, err := "", error(nil)
	if isNew {
		kind, err = t.start(ctx, now)
	} else {
		kind, err = t.follow(ctx, now)
	}
	if err != nil {
		return err
	}
	if t.session.Status == handoff {
		t.say(t.flow.Definition.HandoffMessage)
	}
	t.session.LastActivityAt = clock.Moment{Time: now}
	t.session.ExpiresAt = clock.Moment{Time: now.Add(time.Duration(t.flow.Definition.IdleMinutes) * time.Minute)}
	save := sessions.Update
	if isNew {
		save = sessions.Insert
	}
	if err := save(ctx, tx, t.session); err != nil {
		return err
	}
	replies := make([]string, len(t.outgoing))
	for index := range t.outgoing {
		replies[index] = t.outgoing[index].body
	}
	input := text.Truncate(t.said.body, longestInput)
	return addStep(ctx, tx, t.session.ID, kind, &t.said.message, &input, map[string]any{
		"replies": replies, "menu": t.session.State.Menu, "mode": t.session.State.Mode, "status": t.session.Status,
	})
}

func (t *turn) say(body string) { t.outgoing = append(t.outgoing, plain(body)) }

func (t *turn) show(ctx context.Context, known *menu) error {
	channel, err := channels.Find(ctx, t.info.ChannelKind)
	if err != nil {
		return err
	}
	var limits *messaging.Limits
	if channel != nil {
		limits = channel.Limits
	}
	t.outgoing = append(t.outgoing, known.message(limits))
	return nil
}

func (t *turn) passOn(now time.Time, openTicket bool, summary string) {
	t.session.end(handoff, now)
	t.openTicket, t.summary = openTicket, summary
}

func (t *turn) start(ctx context.Context, now time.Time) (kind string, err error) {
	party := partyOf(t.info)
	chosen, first, err := t.flow.profileOf(ctx, party)
	if err != nil {
		return "", err
	}
	t.session = &session{
		ID: clock.NewID(), FlowID: t.flow.ID, FlowName: t.flow.Name, ConversationID: t.info.ID, Status: active,
		State: state{Mode: inMenu, Menu: first}, StartedAt: clock.ExactAt(now),
	}
	if party != nil {
		t.session.PartyType, t.session.PartyID = &party.Type, &party.ID
	}
	if chosen != "" {
		t.session.ProfileKey = &chosen
	}
	if t.flow.Definition.asksPerson(t.said.body) {
		t.passOn(now, true, "")
		return askedPerson, nil
	}
	if t.flow.Definition.Greeting != nil {
		t.say(*t.flow.Definition.Greeting)
	}
	if known := t.flow.Definition.menu(first); known != nil {
		return started, t.show(ctx, known)
	}
	t.passOn(now, true, "")
	return started, nil
}

func (t *turn) follow(ctx context.Context, now time.Time) (kind string, err error) {
	current := &t.session.State
	switch {
	case t.flow.Definition.asksPerson(t.said.body):
		t.passOn(now, true, "")
		return askedPerson, nil
	case current.Mode == inAgent:
		return talked, t.talk(ctx, now)
	}
	open := t.flow.Definition.menu(current.Menu)
	if open != nil {
		if picked := open.choose(t.said.body, t.said.optionID); picked != nil {
			return chosen, t.act(ctx, picked, now)
		}
	}
	if current.Misses < math.MaxUint8 {
		current.Misses++
	}
	if current.Misses > t.flow.Definition.MaxMisses {
		t.passOn(now, true, "")
		return misunderstood, nil
	}
	t.say(t.flow.Definition.Fallback)
	if open == nil {
		return misunderstood, nil
	}
	return misunderstood, t.show(ctx, open)
}

func (t *turn) act(ctx context.Context, picked *option, now time.Time) error {
	current := &t.session.State
	current.Misses = 0
	switch wanted := &picked.Action; wanted.Type {
	case opensMenu:
		if next := t.flow.Definition.menu(wanted.Menu); next != nil {
			current.Menu = next.Key
			return t.show(ctx, next)
		}
	case sendsMessage:
		t.say(wanted.Text)
		if wanted.End {
			t.session.end(resolved, now)
		} else if open := t.flow.Definition.menu(current.Menu); open != nil {
			return t.show(ctx, open)
		}
	case talksToAgent:
		goal, agent := picked.Label, string(wanted.AgentID)
		if wanted.Goal != nil && strings.TrimSpace(*wanted.Goal) != "" {
			goal += ": " + *wanted.Goal
		}
		current.Mode, current.AgentID, current.Goal = inAgent, &agent, &goal
		return t.talk(ctx, now)
	case passesOn:
		t.passOn(now, wanted.OpenTicket, picked.Label)
	}
	return nil
}

func (t *turn) talk(ctx context.Context, now time.Time) error {
	service, available, err := module.Provider[agents.Conversations](ctx)
	if err != nil {
		return err
	}
	current := &t.session.State
	if !available || current.AgentID == nil {
		t.passOn(now, true, "")
		return nil
	}
	said, err := t.inbox.Transcript(ctx, t.info.ID, transcriptLines)
	if err != nil {
		return err
	}
	question := agents.Question{AgentID: *current.AgentID, Conversation: t.info.ID, Party: partyOf(t.info), Transcript: make([]agents.Line, len(said))}
	for index := range said {
		question.Transcript[index] = agents.Line(said[index])
	}
	if current.Goal != nil {
		question.Goal = *current.Goal
	}
	reply, err := service.Converse(ctx, question)
	if err != nil {
		slog.WarnContext(ctx, "bot agent failed, passing to a person", "error", err, "conversation", t.info.ID)
		t.passOn(now, true, "")
		return nil
	}
	if strings.TrimSpace(reply.Text) != "" {
		t.say(reply.Text)
	}
	note := text.Truncate(reply.Summary, longestNote)
	t.session.Note = &note
	switch reply.Outcome {
	case agents.Resolved:
		t.session.end(resolved, now)
	case agents.Handoff:
		t.passOn(now, true, reply.Summary)
	}
	return nil
}

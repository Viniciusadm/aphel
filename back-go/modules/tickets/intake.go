package tickets

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/contracts/sla"
	"aphel/contracts/tickets"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/modules/tickets/triage"
	"aphel/record"
)

const (
	createFromMessages = "create_from_messages"
	reopenDays         = "reopen_days"
	usualReopenDays    = 7
	usualSubject       = "Atendimento"
)

var numberInSubject = regexp.MustCompile(`^[^#]*#(\d+)`)

type link struct {
	Type string `json:"record_type"`
	ID   string `json:"record_id"`
}

type incoming struct {
	Automatic    bool            `json:"automatic"`
	Handler      json.RawMessage `json:"handler"`
	Links        []link          `json:"links"`
	Conversation string          `json:"conversation_id"`
	Subject      *string         `json:"subject"`
	Excerpt      *string         `json:"excerpt"`
	Peer         *string         `json:"peer"`
	PeerName     *string         `json:"peer_name"`
	ChannelKind  *string         `json:"channel_kind"`
	MessageType  *string         `json:"message_type"`
	UnknownReply bool            `json:"reply_to_unknown"`
	SentBy       *string         `json:"sent_by_user_id"`
}

func written(text *string) string {
	if text == nil {
		return ""
	}
	return strings.TrimSpace(*text)
}

func (i *incoming) handled() bool {
	return i.Automatic || len(i.Handler) > 0 && string(i.Handler) != "null"
}

func (i *incoming) refs() []change.Ref {
	var refs []change.Ref
	for _, linked := range i.Links {
		if id, valid := clock.ParseID(linked.ID); valid && linked.Type != "" {
			refs = append(refs, change.Ref{Type: linked.Type, ID: id})
		}
	}
	return refs
}

func (i *incoming) title() string {
	return cmp.Or(desk.FirstLine(written(i.Subject)), desk.FirstLine(written(i.Excerpt)), written(i.PeerName), written(i.Peer), usualSubject)
}

func consumeMessage(ctx context.Context, event change.Event) error {
	var message incoming
	if err := json.Unmarshal(event.Payload, &message); err != nil {
		return err
	}
	ctx = desk.AsSystem(ctx)
	if event.Type == messaging.EventSent {
		return answered(ctx, &event, &message)
	}
	links := message.refs()
	if message.handled() || event.Record != nil && (len(links) == 0 || links[0] != *event.Record) {
		return nil
	}
	settings, err := module.SettingsOf(ctx, tickets.Key)
	if err != nil || !settings.Flag(createFromMessages) {
		return err
	}
	conversation, valid := clock.ParseID(message.Conversation)
	if !valid {
		return nil
	}
	settled, err := continues(ctx, links, settings.Number(reopenDays, usualReopenDays))
	if err != nil || settled {
		return err
	}
	if settled, err = mentions(ctx, conversation, written(message.Subject)); err != nil || settled {
		return err
	}
	return begin(ctx, &message, conversation, links, settings)
}

func continues(ctx context.Context, links []change.Ref, days int64) (bool, error) {
	var known []string
	for _, linked := range links {
		if linked.Type == tickets.Ticket {
			known = append(known, linked.ID)
		}
	}
	if len(known) == 0 {
		return false, nil
	}
	slices.Sort(known)
	slices.Reverse(known)
	latest := workflow.Kind("")
	for index, id := range known {
		stage, _, err := desk.StageOf(ctx, id)
		if err != nil {
			return false, err
		}
		if stage == nil {
			continue
		}
		if stage.Kind == workflow.Open {
			return true, nil
		}
		if index == 0 {
			latest = stage.Kind
		}
	}
	if latest != workflow.Done {
		return false, nil
	}
	at, err := resolvedAt(ctx, known[0])
	if err != nil || at == nil || !desk.Until(*at, days) {
		return false, err
	}
	return true, reopen(ctx, known[0])
}

func reopen(ctx context.Context, id string) error {
	stage, stages, err := desk.StageOf(ctx, id)
	if err != nil || stage == nil {
		return err
	}
	first := workflow.FirstActive(stages, workflow.Open)
	if first == nil {
		return nil
	}
	return desk.Change(ctx, tickets.Ticket, id, record.Values{"stage_id": first.ID})
}

func numberIn(subject string) int64 {
	found := numberInSubject.FindStringSubmatch(subject)
	if found == nil {
		return 0
	}
	number, err := strconv.ParseInt(found[1], 10, 64)
	if err != nil {
		return 0
	}
	return number
}

func mentions(ctx context.Context, conversation, subject string) (bool, error) {
	number := numberIn(subject)
	if number == 0 {
		return false, nil
	}
	id, err := numbered(ctx, number)
	if err != nil || id == "" {
		return false, err
	}
	if err := desk.Link(ctx, conversation, desk.Ref(id)); err != nil {
		return false, err
	}
	stage, _, err := desk.StageOf(ctx, id)
	if err != nil || stage == nil || stage.Kind != workflow.Done {
		return true, err
	}
	return true, reopen(ctx, id)
}

func begin(ctx context.Context, message *incoming, conversation string, links []change.Ref, settings module.Settings) error {
	requester := ""
	if position := slices.IndexFunc(links, func(linked change.Ref) bool { return linked.Type == crm.Contact }); position >= 0 {
		requester = links[position].ID
	}
	channel, err := desk.ChannelOf(ctx, written(message.ChannelKind))
	if err != nil {
		return err
	}
	if !settings.Flag(triage.Enabled) {
		_, err := desk.Open(ctx, &desk.Opening{
			Conversation: conversation, Subject: message.title(), Description: written(message.Excerpt), Channel: channel, Requester: requester,
		})
		return err
	}
	if waiting, err := triage.Pending(ctx, links); err != nil || waiting {
		return err
	}
	return triage.Receive(ctx, &triage.Received{
		Conversation: conversation, Subject: message.title(), Excerpt: written(message.Excerpt), Channel: channel, Requester: requester,
		Sender: written(message.Peer), SenderName: written(message.PeerName), MessageType: written(message.MessageType),
		Automatic: triage.AutomaticNames(settings), UnknownReply: message.UnknownReply,
	})
}

func answered(ctx context.Context, event *change.Event, message *incoming) error {
	if message.SentBy == nil || event.Record == nil || event.Record.Type != tickets.Ticket {
		return nil
	}
	return desk.Saving(ctx, func(ctx context.Context, tx *database.Tx) error {
		first, err := markFirstResponse(ctx, tx, event.Record.ID, event.OccurredAt)
		if err != nil || !first {
			return err
		}
		milestones, found, err := module.Provider[sla.Milestones](ctx)
		if err != nil || !found {
			return err
		}
		return milestones.Reach(ctx, tx, *event.Record, sla.FirstResponse)
	})
}

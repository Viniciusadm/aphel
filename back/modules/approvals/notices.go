package approvals

import (
	"context"
	"strings"

	"aphel/change"
	"aphel/contracts/approvals"
	"aphel/contracts/notifications"
	"aphel/mail"
	"aphel/payload"
	"aphel/text"
)

const (
	noticeRequested = "approval_requested"
	noticeDecided   = "approval_decided"
	noticeOverdue   = "approval_overdue"

	longestNotice = 400
)

var noticeOf = map[string]string{
	eventRequested: noticeRequested, eventAdvanced: noticeRequested, eventOverdue: noticeOverdue,
	approvals.EventApproved: noticeDecided, approvals.EventRejected: noticeDecided, approvals.EventCancelled: noticeDecided,
}

var notices = &notifications.Source{
	Key: "approvals", Accepts: func(event string) bool { return noticeOf[event] != "" }, Intents: intents,
}

func intents(_ context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
	kind := noticeOf[event.Type]
	told := map[string]any{}
	if err := payload.DecodeValues(event.Payload, &told, "approval event"); err != nil {
		return nil, err
	}
	written := func(key string) *string {
		if value := notifications.PayloadText(event.Payload, key); value != "" {
			return &value
		}
		return nil
	}
	var recipients []string
	if kind == noticeDecided {
		if requester := written("requested_by"); requester != nil {
			recipients = append(recipients, *requester)
		}
	} else {
		listed, _ := told["approvers"].([]any)
		for _, one := range listed {
			if id, known := one.(string); known && id != "" {
				recipients = append(recipients, id)
			}
		}
	}
	notice := notifications.Intent{Kind: kind, Record: event.Record, DedupeKey: notifications.EventKey(event, kind), Data: map[string]any{"status": strings.TrimPrefix(event.Type, "approval.")}}
	set(&notice.Title, written("policy_name"))
	for _, key := range []string{"request_id", "policy_key", "record_type", "record_id", "moment"} {
		notice.Data[key] = told[key]
	}
	for _, key := range []string{"resolution_comment", "comment"} {
		if comment := written(key); comment != nil && notice.Body == nil {
			short := text.Truncate(*comment, longestNotice)
			notice.Body = &short
		}
	}
	if id := written("request_id"); id != nil {
		link := "/approvals/" + *id
		notice.Link = &link
	}
	made := make([]notifications.Intent, len(recipients))
	for index, recipient := range recipients {
		made[index] = notice
		made[index].Recipient = recipient
	}
	return made, nil
}

func headline(view *notifications.View, actor string, locale mail.Locale) (string, bool) {
	switch view.Kind {
	case noticeRequested:
		return locale.Pick(actor+" pediu sua aprovação", actor+" asked for your approval"), true
	case noticeOverdue:
		return locale.Pick("Uma aprovação aguardando você passou do prazo", "An approval waiting for you is overdue"), true
	case noticeDecided:
		switch view.Text("status") {
		case string(approvals.Approved):
			return locale.Pick(actor+" aprovou sua solicitação", actor+" approved your request"), true
		case string(approvals.Rejected):
			return locale.Pick(actor+" rejeitou sua solicitação", actor+" rejected your request"), true
		}
		return locale.Pick(actor+" cancelou uma solicitação de aprovação", actor+" cancelled an approval request"), true
	}
	return "", false
}

var texts = &notifications.Texts{
	Headline: headline,
	DefaultPath: func(view *notifications.View) (string, bool) {
		return "/approvals", view.Kind == noticeRequested || view.Kind == noticeDecided || view.Kind == noticeOverdue
	},
}

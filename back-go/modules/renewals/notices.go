package renewals

import (
	"context"

	"aphel/change"
	"aphel/contracts/crm"
	"aphel/contracts/notifications"
	"aphel/outbox"
)

const noticeKind = "renewal_created"

var notices = outbox.Consumer{
	Name:    "renewals.notifications",
	Accepts: func(event string) bool { return event == renewalEvent },
	Consume: notify,
}

func notify(ctx context.Context, event change.Event) error {
	if event.Record == nil || event.Record.Type != crm.Deal {
		return nil
	}
	reader, err := reader(ctx)
	if err != nil {
		return err
	}
	target, err := reader.Target(ctx, event.Record.ID)
	if err != nil || target == nil {
		return err
	}
	told := func(key string) *string {
		if text := notifications.PayloadText(event.Payload, key); text != "" {
			return &text
		}
		return nil
	}
	recipient := target.OwnerID
	if recipient == nil {
		recipient = told("owner_id")
	}
	if recipient == nil {
		return nil
	}
	end := told("contract_end")
	intent := notifications.Intent{
		Recipient: *recipient, Kind: noticeKind, Title: "Renovação criada: " + target.Title, DedupeKey: notifications.EventKey(&event, noticeKind), Record: event.Record,
		Data: map[string]any{
			"renewal_deal_id": event.Record.ID, "original_deal_id": told("original_deal_id"), "original_title": told("original_title"), "contract_end": end,
		},
	}
	if end != nil {
		intent.Body = new("O contrato termina em " + *end)
	}
	_, err = notifications.Dispatch(ctx, intent)
	return err
}

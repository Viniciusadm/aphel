package messaging

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/contracts/party"
	"aphel/database"
	"aphel/jobs"
	"aphel/mailtext"
)

const (
	mostItems       = 100
	inboundAttempts = 8
)

type accepted struct {
	Queued   int `json:"queued"`
	Statuses int `json:"statuses"`
}

type inboundJob struct {
	ChannelID string             `json:"channel_id"`
	Message   *messaging.Inbound `json:"message"`
}

func (c *channel) accept(ctx context.Context, batch *messaging.WebhookBatch) (result accepted, err error) {
	provider, err := c.provider()
	if err != nil {
		return result, err
	}
	for index := range batch.Messages {
		message := &batch.Messages[index]
		message.From = strings.TrimSpace(message.From)
		if provider.ContactKind == party.Phone {
			if phone := mailtext.Phone(message.From); phone != "" {
				message.From = phone
			}
		}
		if strings.TrimSpace(message.ExternalID) == "" || message.From == "" {
			continue
		}
		found, err := knownMessage(ctx, c.id, message.ExternalID)
		if err != nil {
			return result, err
		}
		if found.id != "" {
			continue
		}
		if _, err := jobs.EnqueueNow(ctx, jobs.Job{Kind: inboundKind, Payload: inboundJob{c.id, message}, MaxAttempts: inboundAttempts}); err != nil {
			return result, err
		}
		result.Queued++
	}
	for index := range batch.Statuses {
		update := &batch.Statuses[index]
		if !slices.Contains([]string{sent, "delivered", "read", failed}, update.Status) {
			continue
		}
		if err := c.applyDelivery(ctx, update); err != nil {
			return result, err
		}
		result.Statuses++
	}
	return result, nil
}

func (c *channel) applyDelivery(ctx context.Context, update *messaging.StatusUpdate) error {
	changed, err := applyStatus(ctx, c.id, update)
	if err != nil || !changed {
		return err
	}
	written, err := sentMessage(ctx, c.id, update.ExternalID)
	if err != nil || written == nil {
		return err
	}
	found, err := storedConversation(ctx, written.conversationID)
	if err != nil || found == nil {
		return err
	}
	ctx = access.With(ctx, access.System())
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		return found.publish(ctx, tx, eventStatusChanged, written.payload(c, found))
	})
}

func receive(ctx context.Context, job jobs.Reserved) error {
	var queued inboundJob
	if err := job.Read(&queued); err != nil {
		return err
	}
	id, valid := clock.ParseID(queued.ChannelID)
	if !valid {
		return invalidJob("channel_id")
	}
	found, err := findChannel(ctx, id)
	if err != nil || found == nil {
		return err
	}
	return found.ingest(ctx, queued.Message)
}

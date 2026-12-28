package messaging

import (
	"context"
	"fmt"
	"log/slog"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/fault"
	"aphel/jobs"
	"aphel/mailtext"
)

const (
	pollKind        = "messaging.poll"
	pollChannelKind = "messaging.poll_channel"
	rereadKind      = "messaging.reread"
	mediaKind       = "messaging.media"
	inboundKind     = "messaging.inbound"
	sendKind        = "messaging.send"

	pollBatch      = 25
	rereadAttempts = 3
)

type channelJob struct {
	ChannelID string `json:"channel_id"`
}

type rereadJob struct {
	ChannelID string `json:"channel_id"`
	After     uint64 `json:"after"`
	Until     uint64 `json:"until"`
}

type messageJob struct {
	MessageID string `json:"message_id"`
}

func invalidJob(key string) error {
	return fault.New(fault.Validation, "invalid_job_payload", "missing "+key)
}

func jobTarget[T any](job jobs.Reserved, key string, id func(*T) string) (read T, err error) {
	if err := job.Read(&read); err != nil {
		return read, err
	}
	if _, valid := clock.ParseID(id(&read)); !valid {
		return read, invalidJob(key)
	}
	return read, nil
}

func queuePolls(ctx context.Context, _ jobs.Reserved) error {
	found, err := pollingChannels(ctx)
	if err != nil {
		return err
	}
	for _, id := range found {
		if _, err := jobs.EnqueueNow(ctx, jobs.Job{Kind: pollChannelKind, Payload: channelJob{id}, UniqueKey: "messaging.poll:" + id, MaxAttempts: 1}); err != nil {
			return err
		}
	}
	return nil
}

func pollChannel(ctx context.Context, job jobs.Reserved) error {
	wanted, err := jobTarget(job, "channel_id", func(read *channelJob) string { return read.ChannelID })
	if err != nil {
		return err
	}
	found, err := findChannel(ctx, wanted.ChannelID)
	if err != nil || found == nil || !found.active || found.enabled == nil || found.enabled.Fetch == nil {
		return err
	}
	problem, err := found.poll(ctx)
	if err != nil {
		return err
	}
	return recordPoll(ctx, found.id, optional(problem))
}

func (c *channel) poll(ctx context.Context) (problem string, err error) {
	actor, err := c.actingScope(ctx)
	if err != nil {
		return "", err
	}
	if actor == nil {
		return "no active member can act for this channel", nil
	}
	connection, err := c.connection(ctx)
	if err != nil {
		return "", err
	}
	batch, failure := c.enabled.Fetch(access.With(ctx, actor), connection, c.fetched, pollBatch)
	if failure != nil {
		return failure.Error(), nil
	}
	reached := c.fetched
	reach := func(state messaging.FetchState) error {
		if equal(state.Validity, reached.Validity) && equal(state.LastUID, reached.LastUID) {
			return nil
		}
		reached = state
		return saveFetched(ctx, c.id, state)
	}
	if err := reach(batch.State); err != nil {
		return "", err
	}
	for _, fetched := range batch.Messages {
		if fetched.Message != nil {
			if failure := c.ingest(ctx, fetched.Message); failure != nil {
				return mailtext.Truncate(fmt.Sprintf("message %d not stored: %s", fetched.UID, fault.From(failure).CodeName()), longestProblem), nil
			}
		}
		if err := reach(messaging.FetchState{Validity: batch.State.Validity, LastUID: &fetched.UID}); err != nil {
			return "", err
		}
	}
	return "", nil
}

func equal(left, right *uint64) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func reread(ctx context.Context, job jobs.Reserved) error {
	wanted, err := jobTarget(job, "channel_id", func(read *rereadJob) string { return read.ChannelID })
	if err != nil {
		return err
	}
	found, err := findChannel(ctx, wanted.ChannelID)
	if err != nil || found == nil {
		return err
	}
	last, err := found.readAgain(ctx, wanted.After)
	if err != nil || last <= wanted.After || last >= wanted.Until {
		return err
	}
	_, err = jobs.EnqueueNow(ctx, jobs.Job{Kind: rereadKind, Payload: rereadJob{found.id, last, wanted.Until}, MaxAttempts: rereadAttempts})
	return err
}

func (c *channel) readAgain(ctx context.Context, after uint64) (last uint64, err error) {
	provider, err := c.provider()
	if err != nil {
		return 0, err
	}
	actor, err := c.actingScope(ctx)
	if err != nil {
		return 0, err
	}
	if actor == nil {
		actor = access.System()
	}
	connection, err := c.connection(ctx)
	if err != nil {
		return 0, err
	}
	batch, err := provider.Fetch(access.With(ctx, actor), connection, messaging.FetchState{Validity: c.fetched.Validity, LastUID: &after}, pollBatch)
	if err != nil {
		return 0, fault.New(fault.Unavailable, "messaging_reread_failed", err.Error())
	}
	changed := 0
	for _, fetched := range batch.Messages {
		last = max(last, fetched.UID)
		if fetched.Message == nil {
			continue
		}
		known, err := knownMessage(ctx, c.id, fetched.Message.ExternalID)
		if err != nil {
			return 0, err
		}
		if known.direction != inbound {
			continue
		}
		rewritten, err := refresh(ctx, known.id, fetched.Message)
		if err != nil {
			return 0, err
		}
		if rewritten {
			changed++
		}
	}
	slog.InfoContext(ctx, "received messages read again", "channel", c.name, "after", after, "last", last, "changed", changed)
	return last, nil
}

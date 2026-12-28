package messaging

import (
	"context"
	"flag"

	"aphel/cli"
	"aphel/jobs"
)

var rereadCommand = cli.Command{
	Name: "messaging reread", Reach: cli.OneTenant,
	About: "Read the latest emails of each mailbox again and fix the text and formatting of the ones already stored; nothing new is created",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		last := flags.Uint64("last", 300, "How many of the latest emails of each mailbox")
		return func(ctx context.Context, call *cli.Call) error {
			ctx, _, err := call.Open(ctx)
			if err != nil {
				return err
			}
			return queueReread(ctx, call, *last)
		}
	},
}

func queueReread(ctx context.Context, call *cli.Call, last uint64) error {
	mailboxes, err := pollingChannels(ctx)
	if err != nil {
		return err
	}
	for _, id := range mailboxes {
		found, err := findChannel(ctx, id)
		if err != nil {
			return err
		}
		if found == nil || found.fetched.LastUID == nil {
			continue
		}
		until := *found.fetched.LastUID
		if _, err := jobs.EnqueueNow(ctx, jobs.Job{Kind: rereadKind, Payload: rereadJob{id, until - min(until, last), until}, MaxAttempts: rereadAttempts}); err != nil {
			return err
		}
		call.Printf("%s: queued to be read again by the worker\n", found.name)
	}
	return nil
}

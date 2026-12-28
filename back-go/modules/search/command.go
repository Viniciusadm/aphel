package search

import (
	"context"
	"flag"
	"log/slog"
	"time"

	"aphel/cli"
	"aphel/module"
)

var reindexCommand = cli.Command{
	Name: "search reindex", Reach: cli.OneTenant, About: "Rebuild the global search index (all record types unless filtered)",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		kind := flags.String("record-type", "", "Record type to reindex, such as contact or deal")
		return func(ctx context.Context, call *cli.Call) error {
			ctx, _, err := call.Open(ctx)
			if err != nil {
				return err
			}
			return rebuild(ctx, *kind)
		}
	},
}

func rebuild(ctx context.Context, kind string) error {
	if kind != "" {
		registry, err := module.Registry(ctx)
		if err != nil {
			return err
		}
		if _, err := registry.Require(kind); err != nil {
			return err
		}
	}
	done, _, err := reindexAll(ctx, reindexing{RecordType: kind}, time.Time{})
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "search index rebuilt", "indexed", done.Indexed, "removed", done.Removed)
	return nil
}

package org_export

import (
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"os"

	"aphel/access"
	"aphel/cli"
	"aphel/clock"
	"aphel/contracts/search"
	"aphel/fault"
	"aphel/module"
)

type exporter struct{}

func (exporter) ExportOrganization(ctx context.Context, path string) error {
	_, err := exportAs(ctx, "", true, path)
	return err
}

func exportAs(ctx context.Context, email string, withFiles bool, path string) (*summary, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	user, err := operator(ctx, email)
	if err != nil {
		return nil, err
	}
	scope, err := app.LoadScope(ctx, user)
	if err != nil {
		return nil, err
	}
	if scope == nil {
		return nil, fault.New(fault.Configuration, "", "the operator has no access")
	}
	counted, err := write(access.With(ctx, scope), clock.NewID(), withFiles, path)
	if err != nil {
		os.Remove(path)
	}
	return counted, err
}

var exportCommand = cli.Command{
	Name: "org export", Reach: cli.OneTenant, Required: []string{"output"},
	About: "Write a full backup of the installation (records, relationships, files, configuration, members and manifest) to a zip file",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		output := flags.String("output", "", "Path of the zip file to write")
		without := flags.Bool("without-files", false, "Leave the attached files out of the archive")
		actor := flags.String("as", "", "Email of the active user whose access is used (default: the first administrator)")
		return func(ctx context.Context, call *cli.Call) error {
			ctx, _, err := call.Open(ctx)
			if err != nil {
				return err
			}
			counted, err := exportAs(ctx, *actor, !*without, *output)
			if err != nil {
				return err
			}
			slog.InfoContext(ctx, "installation exported", "output", *output, "bytes", counted.ArchiveBytes)
			return show(call, counted)
		}
	},
}

var importCommand = cli.Command{
	Name: "org import", Reach: cli.OneTenant, Arguments: []string{"<archive>"},
	About: "Restore a full backup into an empty installation (not installed yet)",
	Prepare: cli.Plain(func(ctx context.Context, call *cli.Call) error {
		ctx, _, err := call.Open(ctx)
		if err != nil {
			return err
		}
		done, err := restore(ctx, call.Argument())
		if err != nil {
			return err
		}
		maintenance, enabled, err := module.Provider[search.Maintenance](ctx)
		if err != nil {
			return err
		}
		if enabled {
			rebuilt, err := maintenance.Rebuild(ctx)
			if err != nil {
				return err
			}
			slog.InfoContext(ctx, "search index rebuilt", "indexed", rebuilt.Indexed)
		}
		return show(call, done)
	}),
}

func show(call *cli.Call, value any) error {
	written, err := json.MarshalIndent(value, "", "  ")
	if err == nil {
		call.Printf("%s\n", written)
	}
	return err
}

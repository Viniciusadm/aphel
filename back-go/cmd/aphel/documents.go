package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"

	"aphel/access"
	"aphel/catalog"
	"aphel/cli"
	"aphel/fault"
	"aphel/openapi"
	"aphel/schema"
)

var openapiCommand = cli.Command{
	Name: "openapi", Offline: true,
	About: "Print the OpenAPI document (compact JSON) used to generate the web client",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		console := flags.Bool("console", false, "Print the console API of multi-tenant installations instead")
		return func(_ context.Context, call *cli.Call) error {
			document := openapi.Platform
			if *console {
				document = openapi.Console
			}
			_, err := call.Output.Write(document)
			return err
		}
	},
}

var entitySchemaCommand = cli.Command{
	Name: "entity-schema", Offline: true, Arguments: []string{"<definition>"}, Required: []string{"key"},
	About: "Print the managed MySQL schema of a declarative entity",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		key := flags.String("key", "", "Entity key, such as plugin.record")
		return func(_ context.Context, call *cli.Call) error {
			content, err := os.ReadFile(call.Argument())
			if err != nil {
				return err
			}
			declared, err := schema.Read(content)
			if err != nil {
				return err
			}
			read := access.Permission(*key + ".read")
			if !read.Valid() {
				return fault.Newf(fault.Validation, "", "invalid entity permission: %s", read)
			}
			entity, err := declared.Entity(*key, read)
			if err != nil {
				return err
			}
			statements, err := schema.Statements(entity)
			if err != nil {
				return err
			}
			for _, statement := range statements {
				call.Printf("%s;\n", statement)
			}
			return nil
		}
	},
}

var catalogCommand = cli.Command{
	Name: "catalog", Offline: true,
	About: "Describe the platform of this build: plugins, operations, hooks, contribution points, traits, entities, events and permissions",
	Prepare: func(flags *flag.FlagSet) cli.Runner {
		asJSON := flags.Bool("json", false, "Print the catalog as JSON")
		markdown := flags.String("markdown", "", "Print a documentation page: hooks or host")
		sdk := flags.String("sdk", "", "Print the constants of an SDK: rust, js or js-types")
		return func(_ context.Context, call *cli.Call) error {
			document := catalog.Build(call.App, func(key string) bool {
				declared, _ := call.App.Module(key)
				return declared.Required
			})
			text := document.Summary()
			var err error
			switch {
			case *asJSON:
				writer := json.NewEncoder(call.Output)
				writer.SetEscapeHTML(false)
				writer.SetIndent("", "  ")
				return writer.Encode(document)
			case *markdown == "hooks":
				text = document.Hooked()
			case *markdown == "host":
				text = document.Host()
			case *markdown != "":
				err = fault.Newf(fault.Validation, "", "unknown page %q: use hooks or host", *markdown)
			case *sdk != "":
				text, err = document.SDK(*sdk)
			}
			if err == nil {
				call.Printf("%s", text)
			}
			return err
		}
	},
}

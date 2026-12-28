package connectors

import (
	"context"
	"encoding/json"
	"slices"

	"aphel/access"
	"aphel/contracts/connectors"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
)

const (
	codeUnknownSource = "connector_unknown_source"
	codeUnknownQuery  = "connector_unknown_query"
	codeWithoutOwner  = "connector_without_owner"
	codeNoIntake      = "connector_intake_unavailable"
)

type intake struct {
	key         string
	label       string
	source      *string
	declaration connectors.IntakeDeclaration
	receive     func(ctx context.Context, owner string, file *connectors.IntakeFile) (*connectors.Outcome, error)
}

type source struct {
	key         string
	label       string
	declaration connectors.SourceDeclaration
}

func labelOf(label *string, title, key string) string {
	switch {
	case label != nil:
		return *label
	case title != "":
		return title
	}
	return key
}

func intakes(ctx context.Context) ([]intake, error) {
	declared, err := module.Extensions[*connectors.Intake](ctx)
	if err != nil {
		return nil, err
	}
	var found []intake
	for _, one := range declared {
		found = append(found, intake{
			key: one.Key, label: labelOf(one.Declaration.Label, "", one.Key), declaration: one.Declaration,
			receive: func(ctx context.Context, _ string, file *connectors.IntakeFile) (*connectors.Outcome, error) {
				return one.Receive(ctx, file)
			},
		})
	}
	contributed, err := module.Contributions(ctx, connectors.IntakePoint)
	if err != nil {
		return nil, err
	}
	for _, one := range contributed {
		var declaration connectors.IntakeDeclaration
		if payload.DecodeValues(one.Data, &declaration, "connector intake") != nil {
			declaration = connectors.IntakeDeclaration{}
		}
		found = append(found, intake{one.Name, labelOf(declaration.Label, one.Title, one.Name), &one.Source, declaration, asOwner(one.Call)})
	}
	return found, nil
}

func asOwner(call func(context.Context, any) (json.RawMessage, error)) func(context.Context, string, *connectors.IntakeFile) (*connectors.Outcome, error) {
	return func(ctx context.Context, owner string, file *connectors.IntakeFile) (*connectors.Outcome, error) {
		app, err := module.From(ctx)
		if err != nil {
			return nil, err
		}
		scope, err := app.LoadScope(ctx, owner)
		if err != nil {
			return nil, err
		}
		if scope == nil {
			return nil, fault.New(fault.Conflict, codeWithoutOwner, "the person who created this connector is no longer active; create the connector again")
		}
		written, err := call(access.With(ctx, scope), file)
		if err != nil {
			return nil, err
		}
		outcome := &connectors.Outcome{}
		if payload.DecodeValues(written, outcome, "connector intake outcome") != nil {
			return &connectors.Outcome{Status: connectors.Accepted}, nil
		}
		return outcome, nil
	}
}

func sources(ctx context.Context) ([]source, error) {
	contributed, err := module.Contributions(ctx, connectors.SourcePoint)
	if err != nil {
		return nil, err
	}
	var found []source
	for _, one := range contributed {
		var declaration connectors.SourceDeclaration
		if payload.DecodeValues(one.Data, &declaration, "connector source") == nil {
			found = append(found, source{one.Name, labelOf(declaration.Label, one.Title, one.Name), declaration})
		}
	}
	return found, nil
}

func declaredQuery(ctx context.Context, wanted, query string) (*connectors.QueryDeclaration, error) {
	declared, err := sources(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(declared, func(one source) bool { return one.key == wanted })
	if at < 0 {
		return nil, fault.Newf(fault.NotFound, codeUnknownSource, "no installed module or plugin declares the source %s", wanted)
	}
	queries := declared[at].declaration.Queries
	position := slices.IndexFunc(queries, func(one connectors.QueryDeclaration) bool { return one.Key == query })
	if position < 0 {
		return nil, fault.Newf(fault.NotFound, codeUnknownQuery, "the source %s does not declare the query %s", wanted, query)
	}
	return &queries[position], nil
}

package dependencies

import (
	"context"

	"aphel/change"
	"aphel/contracts/ai"
	"aphel/contracts/dependencies"
	"aphel/module"
)

var Module = module.Module{
	Key:         dependencies.Key,
	Name:        "Dependencies",
	Description: `"Record A depends on record B" between staged records of any type: blocks closing while a dependency is open, refuses cycles and announces when dependencies finish`,
	Requires:    []string{"workflow"},
	Tables:      []string{dependenciesTable},
	Migrations:  []module.Migration{{Version: 1, Description: "create record dependencies", File: "0001_create_record_dependencies.sql"}},
	Contracts:   []module.Contract{dependencies.Contract},
	Extensions:  []any{writer{}, guard, contextSource},
	Routes:      routes,
}

var contextSource = &ai.ContextSource{
	Key:     "dependencies.links",
	Applies: func(string) bool { return true },
	Sections: func(ctx context.Context, request *ai.ContextRequest) ([]ai.Section, error) {
		found, err := overviewOf(ctx, change.Ref{Type: request.Type, ID: request.ID})
		if err != nil {
			return nil, err
		}
		waiting, first := described(found.dependsOn)
		blocking, second := described(found.dependents)
		return []ai.Section{{Key: "waiting_on", Data: waiting}, {Key: "blocking", Data: blocking, Sources: append(first, second...)}}, nil
	},
}

func described(items []linked) (data []any, sources []ai.Source) {
	data = []any{}
	for _, item := range items {
		if item.label == nil {
			continue
		}
		var stage *string
		if item.stage != nil {
			stage = &item.stage.Name
		}
		sources = append(sources, ai.Source{Type: item.other.Type, ID: item.other.ID, Label: item.label.Title})
		data = append(data, map[string]any{"title": item.label.Title, "stage": stage, "open": isOpen(item.stage)})
	}
	return data, sources
}

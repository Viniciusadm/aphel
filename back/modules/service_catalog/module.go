package service_catalog

import (
	"context"
	"strings"

	"aphel/access"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/configuration"
	"aphel/contracts/services"
	"aphel/module"
	"aphel/record"
)

var Module = module.Module{
	Key:         services.Key,
	Name:        "Service catalog",
	Description: "The services a company handles: description, responsible team, default priority, the information each one needs, instructions for the AI and how it may run (manual, assisted or autonomous)",
	Permissions: []access.Definition{
		{Permission: services.Read, RecordScoped: true, Roles: []string{"admin", "manager", "member"}},
		{Permission: services.Manage},
	},
	Entities: []*record.Entity{entity},
	Tables:   []string{servicesTable},
	Extensions: []any{
		services.Catalog(catalog{}), &record.Hooks{Priority: module.UsualPriority, Types: []string{services.Type}, Saving: fillDefaults},
		knowledgeScope, &aiknowledge.Source{Items: knowledge},
		configuration.Section(section), references,
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create service catalog", File: "0001_create_service_catalog.sql"},
		{Version: 2, Description: "add service tasks", File: "0002_service_tasks.sql"},
		{Version: 3, Description: "who a service is for", File: "0003_service_audience.sql"},
	},
}

var knowledgeScope = &aiknowledge.Scope{
	Kind: aiknowledge.Service, Reference: services.Type,
	Label: serviceLabel.In,
	Targets: func(ctx context.Context) ([]aiknowledge.Target, error) {
		active, err := catalog{}.Active(ctx)
		targets := make([]aiknowledge.Target, len(active))
		for index, service := range active {
			targets[index] = aiknowledge.Target{ID: service.ID, Label: service.Name}
		}
		return targets, err
	},
	Of: func(_ context.Context, _ string, values record.Values) ([]string, error) {
		if id, chosen := values["service_id"].(string); chosen {
			return []string{id}, nil
		}
		return nil, nil
	},
}

func knowledge(ctx context.Context, limit int) ([]aiknowledge.Item, error) {
	active, err := catalog{}.Active(ctx)
	path, items := "/settings/services", make([]aiknowledge.Item, min(limit, len(active)))
	for index := range items {
		service := &active[index]
		var written []string
		for _, text := range []string{textOf(service.Description), textOf(service.Instructions)} {
			if strings.TrimSpace(text) != "" {
				written = append(written, text)
			}
		}
		items[index] = aiknowledge.Item{
			Kind: aiknowledge.Service, Origin: "service", ID: service.ID, Title: service.Name, Text: strings.Join(written, "\n\n"), Path: &path,
		}
	}
	return items, err
}

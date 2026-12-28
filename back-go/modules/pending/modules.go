package pending

import (
	"aphel/access"
	"aphel/module"
)

var Modules = []module.Module{
	{
		Key: "renewals", Name: "Renewals", Required: false,
		Requires: []string{"workflow"},
		After:    []string{"deals", "workflow", "line_items"},
	},
	{
		Key: "goals", Name: "Goals", Required: false,
		After: []string{"deals"},
		Permissions: []access.Definition{
			{Permission: "goals.manage", RecordScoped: true},
		},
	},
	{
		Key: "forecast", Name: "Forecast", Required: false,
		Requires: []string{"deals"},
	},
	{
		Key: "dashboard", Name: "Dashboard", Required: false,
		Permissions: []access.Definition{
			{Permission: "dashboard.manage_boards", RecordScoped: false},
		},
	},
	{
		Key: "reports", Name: "Reports", Required: false,
	},
	{
		Key: "sequences", Name: "Sequences", Required: false,
		After: []string{"email", "people", "tasks"},
		Permissions: []access.Definition{
			{Permission: "sequences.read", RecordScoped: true},
			{Permission: "sequences.enroll", RecordScoped: true},
			{Permission: "sequences.manage", RecordScoped: false},
		},
	},
	{
		Key: "document_library", Name: "Document library", Required: false,
		Permissions: []access.Definition{
			{Permission: "document_library.read", RecordScoped: true},
			{Permission: "document_library.upload", RecordScoped: true},
			{Permission: "document_library.manage", RecordScoped: false},
		},
	},
	{
		Key: "finance", Name: "Finance", Required: false,
		Permissions: []access.Definition{
			{Permission: "finance.read", RecordScoped: false},
			{Permission: "finance.manage", RecordScoped: false},
		},
	},
	{
		Key: "org_export", Name: "Full export", Required: false,
		Permissions: []access.Definition{
			{Permission: "organization.export", RecordScoped: false},
		},
	},
	{
		Key: "quotes", Name: "Quotes", Required: false,
		Extensions: []any{module.PublicPath("quote")},
		Requires:   []string{"documents", "workflow", "deals"},
		After:      []string{"pricing"},
		Permissions: []access.Definition{
			{Permission: "quotes.read", RecordScoped: true},
			{Permission: "quotes.create", RecordScoped: true},
			{Permission: "quotes.update", RecordScoped: true},
			{Permission: "quotes.delete", RecordScoped: true},
			{Permission: "quotes.send", RecordScoped: true},
		},
	},
	{
		Key: "proposals", Name: "Proposals", Required: false,
		Requires: []string{"documents", "deals"},
		After:    []string{"quotes"},
		Permissions: []access.Definition{
			{Permission: "proposals.manage", RecordScoped: false},
			{Permission: "proposals.generate", RecordScoped: false},
		},
	},
	{
		Key: "esign", Name: "Electronic signature", Required: false,
		After: []string{"tasks"},
		Permissions: []access.Definition{
			{Permission: "esign.send", RecordScoped: false},
			{Permission: "esign.view", RecordScoped: false},
		},
	},
	{
		Key: "bots", Name: "Bots", Required: false,
		Requires: []string{"messaging"},
		After:    []string{"ai", "tickets"},
		Permissions: []access.Definition{
			{Permission: "bots.read", RecordScoped: false},
			{Permission: "bots.manage", RecordScoped: false},
		},
	},
	{
		Key: "assistant", Name: "Assistente", Required: false,
		Requires: []string{"ai"},
		Permissions: []access.Definition{
			{Permission: "assistant.use", RecordScoped: false},
			{Permission: "assistant.manage", RecordScoped: false},
		},
	},
}

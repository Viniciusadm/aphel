package pending

import (
	"aphel/access"
	"aphel/module"
)

var Modules = []module.Module{
	{
		Key: "finance", Name: "Finance", Required: false,
		Permissions: []access.Definition{
			{Permission: "finance.read", RecordScoped: false},
			{Permission: "finance.manage", RecordScoped: false},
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
}

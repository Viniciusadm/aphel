package assignment

import (
	"context"

	"aphel/access"
	contract "aphel/contracts/assignment"
	"aphel/module"
)

var Module = module.Module{
	Key:         contract.Key,
	Name:        "Assignment",
	Description: "Record assignment rules (round robin, weighted, least loaded, routing by field)",
	Contracts:   []module.Contract{contract.Contract},
	Tables:      []string{"assignment_rules", "assignment_members", "assignment_states", "assignment_counters", "assignment_assignments"},
	Routes:      routes,
	Permissions: []access.Definition{{Permission: manage, Roles: []string{"admin"}}},
	Extensions: []any{
		section, assignByRule, assignRecord, contract.Selector(selector{}), contract.Hosts(hosts{}),
		&module.Reference{Kind: contract.Rule, Exists: func(ctx context.Context, id string) (bool, error) {
			_, err := readable(ctx, id)
			return module.Exists(err)
		}},
	},
	Migrations: []module.Migration{{Version: 1, Description: "create lead distribution", File: "0001_create_assignment.sql"}},
}

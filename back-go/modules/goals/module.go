package goals

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
)

const orphansJob = "goals.purge_orphans"

var Module = module.Module{
	Key:         "goals",
	Name:        "Goals",
	Description: "Sales goals per user, team or organization (won amount, won deals, completed tasks, new people) and their progress",
	After:       []string{deals.Key},
	Tables:      []string{"goals"},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{orphansJob: func(ctx context.Context, _ jobs.Reserved) error { return purgeOrphans(ctx) }},
	Schedules:   []jobs.Schedule{{Kind: orphansJob, Cron: "0 20 * * * *", MaxAttempts: 2}},
	Consumers: []outbox.Consumer{{
		Name:    "goals.owner_removed",
		Accepts: func(event string) bool { return event == "team.deleted" || event == "member.removed" },
		Consume: func(ctx context.Context, _ change.Event) error { return purgeOrphans(ctx) },
	}},
	Permissions: []access.Definition{{Permission: crm.ManageGoals, RecordScoped: true, Roles: []string{"admin", "manager", "member"}}},
	Extensions:  []any{progressWidget, listOperation, showOperation},
	Migrations: []module.Migration{
		{Version: 1, Description: "create goals", File: "0001_create_goals.sql"},
		{Version: 2, Description: "goal owner set null", File: "0002_goal_owner_set_null.sql"},
	},
}

func routes(r *httpapi.Group) {
	const one, id = "/goals/{goal_id}", "goal_id"
	r.Get("/goals", answerList)
	r.Post("/goals", httpapi.Taking(http.StatusCreated, create))
	r.Get("/goals/owners", httpapi.Listing(ownerOptions))
	r.Get(one, httpapi.Finding(id, show))
	r.Patch(one, httpapi.Revising(id, update))
	r.Delete(one, httpapi.Removing(id, remove))
}

func answerList(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	wanted, err := httpapi.CheckedQuery[listing](r)
	if err != nil {
		return err
	}
	found, total, err := list(r.Context(), &wanted, page.Offset(), page.Size)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

type listInput struct {
	listing
	module.Window
}

type listPage struct {
	Data  []View `json:"data"`
	Total int    `json:"total"`
}

type identified struct {
	ID string `json:"id"`
}

var listOperation = module.Handle(module.Operation[listInput, listPage]{Key: "goals.list"}, module.Spec{
	Description: "Goals the actor reaches, newest period first, each with its progress: { owner_type?: user|team|organization, user_id?, team_id?, metric?, period?, active_on? (YYYY-MM-DD), current?, progress? (default true), page?, per_page? } -> { data, total }",
	Effect:      module.Reads,
}, func(ctx context.Context, input listInput) (listPage, error) {
	offset, limit := input.Bounds()
	found, total, err := list(ctx, &input.listing, offset, limit)
	return listPage{found, total}, err
})

var showOperation = module.Handle(module.Operation[identified, *View]{Key: "goals.get"}, module.Spec{
	Description: "One goal with its progress: { id }", Effect: module.Reads,
}, func(ctx context.Context, input identified) (*View, error) { return show(ctx, input.ID) })

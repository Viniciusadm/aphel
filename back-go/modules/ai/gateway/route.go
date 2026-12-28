package gateway

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/tenant"
)

const (
	routingKind     = "ai.routing"
	tierPrefix      = "tier:"
	taskPrefix      = "task:"
	mostRouteModels = 5
)

type route struct {
	Target  string   `db:"target,key"`
	Models  []string `db:"model_ids"`
	Enabled bool     `db:"enabled"`
}

type routeInput struct {
	Target  string   `json:"target"`
	Models  []string `json:"model_ids"`
	Enabled bool     `json:"enabled,default"`
}

func (r *routeInput) Defaults() { r.Enabled = true }

type routing map[string]route

func tierTarget(tier ai.Tier) string { return tierPrefix + string(tier) }

func taskTarget(task string) string { return taskPrefix + task }

func (r routing) enabled(task string) bool {
	own, routed := r[taskTarget(task)]
	return !routed || own.Enabled
}

func (r routing) modelsFor(task *ai.Task, tier *ai.Tier) []string {
	if own := r[taskTarget(task.Key)]; tier == nil && len(own.Models) > 0 {
		return own.Models
	}
	if tier == nil {
		tier = &task.Tier
	}
	return r[tierTarget(*tier)].Models
}

func routes(ctx context.Context) (routing, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := storedRoutes(ctx, db)
	return routingOf(stored), err
}

func routingOf(stored []route) routing {
	known := make(routing, len(stored))
	for _, found := range stored {
		known[found.Target] = found
	}
	return known
}

func embeddingChanged(tasks []ai.Task, before, after routing) bool {
	first := func(known routing, target string) string {
		if models := known[target].Models; len(models) > 0 {
			return models[0]
		}
		return ""
	}
	targets := []string{tierTarget(ai.Embedding)}
	for _, task := range tasks {
		if task.Tier == ai.Embedding {
			targets = append(targets, taskTarget(task.Key))
		}
	}
	return slices.ContainsFunc(targets, func(target string) bool {
		next := first(after, target)
		return next != "" && next != first(before, target)
	})
}

func tierOf(tasks []ai.Task, target string) (ai.Tier, bool) {
	if written, tiered := strings.CutPrefix(target, tierPrefix); tiered && slices.Contains(ai.Tiers, ai.Tier(written)) {
		return ai.Tier(written), true
	}
	key, tasked := strings.CutPrefix(target, taskPrefix)
	position := slices.IndexFunc(tasks, func(task ai.Task) bool { return task.Key == key })
	if !tasked || position < 0 {
		return "", false
	}
	return tasks[position].Tier, true
}

func buildRoutes(profiles []Profile, tasks []ai.Task, inputs []routeInput) ([]route, fault.Problems) {
	known := map[string]*Model{}
	for index := range profiles {
		for position := range profiles[index].Models {
			model := &profiles[index].Models[position]
			known[model.ID] = model
		}
	}
	var problems fault.Problems
	seen := map[string]bool{}
	built := make([]route, 0, len(inputs))
	for index, input := range inputs {
		path := fmt.Sprintf("routes.%d", index)
		target := strings.TrimSpace(input.Target)
		tier, valid := tierOf(tasks, target)
		switch {
		case !valid:
			problems.Check(path+".target", "must be tier:<tier> or task:<known task>")
			continue
		case seen[target]:
			problems.Check(path+".target", "listed twice")
			continue
		}
		seen[target] = true
		if len(input.Models) > mostRouteModels {
			problems.Check(path+".model_ids", "at most 5 models")
			continue
		}
		models := []string{}
		for position, written := range input.Models {
			at := fmt.Sprintf("%s.model_ids.%d", path, position)
			id, _ := clock.ParseID(strings.TrimSpace(written))
			model := known[id]
			if model == nil {
				problems.Check(at, "unknown model")
				continue
			}
			if !model.supports(tier.Needs()) {
				problems.Check(at, model.Model+" cannot serve "+string(tier))
			}
			if !slices.Contains(models, id) {
				models = append(models, id)
			}
		}
		built = append(built, route{Target: target, Models: models, Enabled: input.Enabled})
	}
	return built, problems
}

func routeSnapshot(stored []route) map[string]any {
	shown := make(map[string]any, len(stored))
	for _, known := range stored {
		shown[known.Target] = map[string]any{"models": known.Models, "enabled": known.Enabled}
	}
	return shown
}

func replaceRouting(ctx context.Context, inputs []routeInput) error {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return err
	}
	profiles, err := Profiles(ctx)
	if err != nil {
		return err
	}
	tasks, err := module.Extensions[ai.Task](ctx)
	if err != nil {
		return err
	}
	proposed, problems := buildRoutes(profiles, tasks, inputs)
	if len(problems) > 0 {
		return problems.Failure("invalid AI routing")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	current, err := storedRoutes(ctx, db)
	if err != nil {
		return err
	}
	changes, err := change.Between(routeSnapshot(current), routeSnapshot(proposed))
	if err != nil {
		return err
	}
	sources, err := module.Extensions[*ai.VectorSource](ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveRoutes(ctx, tx, proposed); err != nil {
			return err
		}
		if len(sources) > 0 && embeddingChanged(tasks, routingOf(current), routingOf(proposed)) {
			if err := requestReindex(ctx, tx); err != nil {
				return err
			}
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: routingKind, ID: nobody}, Type: "ai_routing.updated", Payload: map[string]any{"routes": len(proposed)}, Changes: changes,
		})
	})
}

func requestReindex(ctx context.Context, tx *database.Tx) error {
	_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: ReindexJob, Payload: map[string]any{}, UniqueKey: ReindexJob})
	return err
}

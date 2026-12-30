package teaching

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"aphel/contracts/ai"
	"aphel/contracts/aiknowledge"
	"aphel/module"
	"aphel/modules/ai/agents"
	"aphel/organization"
)

type place struct {
	kind    string
	label   string
	targets []aiknowledge.Target
}

type places struct {
	locale string
	known  []place
}

type targetAnswer struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type placeAnswer struct {
	Kind    string         `json:"kind"`
	Label   string         `json:"label"`
	Targets []targetAnswer `json:"targets"`
}

func pick(locale, portuguese, english string) string {
	if strings.HasPrefix(strings.ToLower(locale), "pt") {
		return portuguese
	}
	return english
}

func knownPlaces(ctx context.Context) (*places, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	locale := profile.Locale
	found := &places{locale: locale}
	helpers, err := agents.All(ctx)
	if err != nil {
		return nil, err
	}
	ofAgents := place{kind: aiknowledge.ScopeAgent, label: pick(locale, "Agente", "Agent")}
	for index := range helpers {
		ofAgents.targets = append(ofAgents.targets, aiknowledge.Target{ID: helpers[index].ID, Label: helpers[index].Name})
	}
	found.known = append(found.known, ofAgents)
	declared, err := module.Extensions[*aiknowledge.Scope](ctx)
	if err != nil {
		return nil, err
	}
	for _, scope := range declared {
		targets, err := scope.Targets(ctx)
		if err != nil {
			return nil, err
		}
		found.known = append(found.known, place{scope.Kind, scope.Label(locale), targets})
	}
	ofTasks, err := taskPlace(ctx, locale)
	found.known = append(found.known, ofTasks)
	return found, err
}

func taskPlace(ctx context.Context, locale string) (place, error) {
	tasks, err := module.Extensions[ai.Task](ctx)
	if err != nil {
		return place{}, err
	}
	var targets []aiknowledge.Target
	for _, task := range tasks {
		if task.Tier.Needs() == ai.Chats {
			targets = append(targets, aiknowledge.Target{ID: task.Key, Label: pick(locale, task.LabelPT, task.LabelEN)})
		}
	}
	slices.SortStableFunc(targets, func(left, right aiknowledge.Target) int { return cmp.Compare(left.Label, right.Label) })
	writing := aiknowledge.Target{ID: aiknowledge.Writing, Label: pick(locale, "Escrever para clientes", "Writing to customers")}
	return place{aiknowledge.ScopeTask, pick(locale, "Tarefa da IA", "AI task"), append([]aiknowledge.Target{writing}, targets...)}, nil
}

func (p *places) of(kind string) *place {
	if position := slices.IndexFunc(p.known, func(known place) bool { return known.kind == kind }); position >= 0 {
		return &p.known[position]
	}
	return nil
}

func (p *place) target(matches func(aiknowledge.Target) bool) *aiknowledge.Target {
	if p == nil {
		return nil
	}
	if position := slices.IndexFunc(p.targets, matches); position >= 0 {
		return &p.targets[position]
	}
	return nil
}

func (p *places) find(kind, id string) *aiknowledge.Target {
	return p.of(kind).target(func(target aiknowledge.Target) bool { return target.ID == id })
}

func (p *places) named(kind, name string) *aiknowledge.Target {
	return p.of(kind).target(func(target aiknowledge.Target) bool { return target.Label == name || target.ID == name })
}

func (p *places) everywhere() string { return pick(p.locale, "Toda a IA", "All AI") }

func (p *places) describe(kind, id string) (string, bool) {
	if kind == aiknowledge.ScopeAll {
		return p.everywhere(), true
	}
	target := p.find(kind, id)
	if target == nil {
		return "", false
	}
	return p.of(kind).label + ": " + target.Label, true
}

func (p *places) label(known *rule) string {
	label, _ := p.describe(known.ScopeKind, known.ScopeID)
	return label
}

func (p *places) answer(value *content) *contentAnswer {
	if value == nil {
		return nil
	}
	label, _ := p.describe(value.ScopeKind, value.ScopeID)
	return &contentAnswer{value.Text, label}
}

func (p *places) labels() map[string][]string {
	labels := map[string][]string{}
	for _, known := range p.known {
		names := make([]string, len(known.targets))
		for index, target := range known.targets {
			names[index] = target.Label
		}
		labels[known.kind] = names
	}
	return labels
}

func listPlaces(ctx context.Context) ([]placeAnswer, error) {
	found, err := knownPlaces(ctx)
	if err != nil {
		return nil, err
	}
	answers := []placeAnswer{{aiknowledge.ScopeAll, found.everywhere(), []targetAnswer{}}}
	for _, known := range found.known {
		if len(known.targets) == 0 {
			continue
		}
		targets := make([]targetAnswer, len(known.targets))
		for index, target := range known.targets {
			targets[index] = targetAnswer{target.ID, target.Label}
		}
		answers = append(answers, placeAnswer{known.kind, known.label, targets})
	}
	return answers, nil
}

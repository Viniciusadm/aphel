package teaching

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/ai/agents"
	"aphel/modules/ai/references"
	"aphel/payload"
	"aphel/text"
)

const (
	sectionKey       = "ai_knowledge_rules"
	sectionItem      = "ai_knowledge_rule"
	mostPackageRules = 300
	longestLabel     = 120
)

type packageRule struct {
	_      payload.Strict
	Key    string  `json:"key"`
	Text   string  `json:"text"`
	Scope  string  `json:"scope,default"`
	Target *string `json:"target,omitempty"`
}

func (r *packageRule) Defaults() { r.Scope = aiknowledge.ScopeAll }

func (r *packageRule) target() string {
	if r.Target == nil {
		return ""
	}
	return *r.Target
}

func (c *content) properties() configuration.Snapshot {
	return configuration.Snapshot{{Name: "text", Value: c.Text}, {Name: "scope", Value: c.ScopeKind}, {Name: "target", Value: c.ScopeID}}
}

type portable struct {
	kinds map[string]string
	index *configuration.Index
}

func portableScopes(ctx context.Context) (*portable, error) {
	scopes, err := module.Extensions[*aiknowledge.Scope](ctx)
	if err != nil {
		return nil, err
	}
	found, kinds := &portable{kinds: map[string]string{aiknowledge.ScopeAgent: agents.Reference}}, []string{agents.Reference}
	for _, scope := range scopes {
		if scope.Reference != "" {
			found.kinds[scope.Kind] = scope.Reference
			kinds = append(kinds, scope.Reference)
		}
	}
	found.index, err = configuration.LoadIndex(ctx, kinds...)
	return found, err
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 80 }

func (section) Export(ctx context.Context) (any, error) {
	rules, err := activeRules(ctx)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	scopes, err := portableScopes(ctx)
	if err != nil {
		return nil, err
	}
	exported := make([]packageRule, len(rules))
	for index := range rules {
		known := &rules[index]
		target := known.ScopeID
		if kind := scopes.kinds[known.ScopeKind]; kind != "" {
			if key := scopes.index.Key(kind, target); key != "" {
				target = key
			}
		}
		exported[index] = packageRule{Key: "rule_" + strings.ReplaceAll(known.ID, "-", ""), Text: known.Text, Scope: known.ScopeKind}
		if known.PackageKey != nil {
			exported[index].Key = *known.PackageKey
		}
		if target != "" {
			exported[index].Target = &target
		}
	}
	return exported, nil
}

func (p *portable) holds(ctx context.Context, whole *configuration.Package, entry *packageRule, tasks []ai.Task) (bool, error) {
	target := entry.target()
	switch entry.Scope {
	case aiknowledge.ScopeAll:
		return true, nil
	case aiknowledge.ScopeTask:
		return target == aiknowledge.Writing || slices.ContainsFunc(tasks, func(task ai.Task) bool { return task.Key == target }), nil
	}
	kind := p.kinds[entry.Scope]
	if kind == "" {
		return false, nil
	}
	if references.IsID(target) || p.index.ID(kind, target) != "" {
		return true, nil
	}
	declared, err := configuration.PackageReferenceKeys(ctx, whole, kind)
	return declared[target], err
}

func (section) Validate(ctx context.Context, whole *configuration.Package, written any) ([]configuration.Issue, error) {
	rules, issue := configuration.ParseSection[[]packageRule](written)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	scopes, err := portableScopes(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := module.Extensions[ai.Task](ctx)
	if err != nil {
		return nil, err
	}
	var issues []configuration.Issue
	if len(rules) > mostPackageRules {
		issues = append(issues, configuration.Issue{Code: "too_many_rules", Message: fmt.Sprintf("a package can have at most %d rules", mostPackageRules)})
	}
	keys := map[string]bool{}
	for index := range rules {
		entry, path := &rules[index], strconv.Itoa(index)
		issues = append(issues, configuration.CheckKey(entry.Key, path+".key", keys)...)
		if length := len([]rune(strings.TrimSpace(entry.Text))); length == 0 || length > longestRule {
			issues = append(issues, configuration.Issue{Path: path + ".text", Code: "invalid_text", Message: fmt.Sprintf("write between 1 and %d characters", longestRule)})
		}
		held, err := scopes.holds(ctx, whole, entry, tasks)
		if err != nil {
			return nil, err
		}
		if !held {
			issues = append(issues, configuration.Issue{
				Path: path + ".target", Code: "unknown_reference", Message: entry.target() + " exists neither in the package nor in the organization",
			})
		}
	}
	return issues, nil
}

type plannedRule struct {
	item    configuration.Item
	value   *content
	current *rule
	key     string
}

func reconcile(ctx context.Context, written any, applied *configuration.Applied) ([]plannedRule, error) {
	entries, issue := configuration.ParseSection[[]packageRule](written)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	known, err := packagedRules(ctx)
	if err != nil {
		return nil, err
	}
	scopes, err := portableScopes(ctx)
	if err != nil {
		return nil, err
	}
	planned := make([]plannedRule, len(entries))
	for index := range entries {
		entry := &entries[index]
		value := &content{strings.TrimSpace(entry.Text), entry.Scope, scopes.resolve(entry, applied)}
		plan := plannedRule{item: configuration.NewItem(sectionKey, sectionItem, entry.Key, text.Truncate(value.Text, longestLabel)), value: value, key: entry.Key}
		if position := slices.IndexFunc(known, func(stored rule) bool { return *stored.PackageKey == entry.Key }); position >= 0 {
			plan.current = &known[position]
		}
		switch {
		case plan.current == nil:
			plan.item = plan.item.Created(value.properties().New())
		case plan.current.RemovedAt != nil:
			plan.item = plan.item.Compared(nil)
		default:
			plan.item = plan.item.Compared(configuration.Diff(plan.current.content().properties(), value.properties()))
		}
		planned[index] = plan
	}
	return planned, nil
}

func (p *portable) resolve(entry *packageRule, applied *configuration.Applied) string {
	target, kind := entry.target(), p.kinds[entry.Scope]
	if kind == "" || references.IsID(target) {
		return target
	}
	if applied != nil && applied.Resolved(kind, target) != "" {
		return applied.Resolved(kind, target)
	}
	if id := p.index.ID(kind, target); id != "" {
		return id
	}
	return target
}

func (section) Plan(ctx context.Context, _ *configuration.Package, written any) ([]configuration.Item, error) {
	planned, err := reconcile(ctx, written, nil)
	return configuration.ItemsOf(planned, func(plan *plannedRule) configuration.Item { return plan.item }), err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	planned, err := reconcile(ctx, run.Content, run.Applied)
	if err != nil {
		return err
	}
	for index := range planned {
		if run.Decisions.Executes(&planned[index].item) {
			if err := planned[index].apply(ctx, tx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *plannedRule) apply(ctx context.Context, tx *database.Tx) error {
	now := clock.ExactAt(clock.Now())
	made := &ruleChange{ID: clock.NewID(), Action: created, After: p.value, CreatedAt: now}
	if p.current != nil {
		made.Rule, made.Action, made.Before = p.current.ID, updated, p.current.content()
		if err := writeRule(ctx, tx, p.current.ID, p.value, nil, now.Time); err != nil {
			return err
		}
		return keptChanges.Insert(ctx, tx, made)
	}
	taught := &rule{ID: clock.NewID(), Text: p.value.Text, ScopeKind: p.value.ScopeKind, ScopeID: p.value.ScopeID, PackageKey: &p.key, CreatedAt: now, UpdatedAt: now}
	made.Rule = taught.ID
	if err := keptRules.Insert(ctx, tx, taught); err != nil {
		return err
	}
	return keptChanges.Insert(ctx, tx, made)
}

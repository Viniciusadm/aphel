package automations

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/modules/automations/flow"
	"aphel/payload"
	"aphel/portable"
)

const (
	section  = "automations"
	itemKind = "automation"

	codeTypeMismatch = "automation_record_type_mismatch"
	codeNotPortable  = "non_portable_reference"
	codeTooMany      = "too_many_automations"
	codeBroken       = "invalid_definition"
)

type portableAutomation struct {
	_           payload.Strict
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	RecordType  string  `json:"record_type"`
	Trigger     any     `json:"trigger"`
	Definition  any     `json:"definition"`
}

type planned struct {
	item     configuration.Item
	proposed portableAutomation
	current  *Automation
}

type portableAutomations struct{}

func (portableAutomations) Key() string { return section }

func (portableAutomations) Order() int { return 165 }

func (p *portableAutomation) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: p.Name}, {Name: "description", Value: p.Description}, {Name: "record_type", Value: p.RecordType},
		{Name: "trigger", Value: p.Trigger}, {Name: "definition", Value: p.Definition},
	}
}

func (p *portableAutomation) ids() [][2]string {
	return append(idsWithin(p.Trigger, "trigger"), idsWithin(p.Definition, "definition")...)
}

func (p *portableAutomation) tidy() (portableAutomation, error) {
	tidy := portableAutomation{Key: p.Key, Name: strings.TrimSpace(p.Name), Description: tidyDescription(p.Description), RecordType: strings.TrimSpace(p.RecordType)}
	trigger, definition := p.Trigger, p.Definition
	if parsed, err := automation.ParseTrigger(trigger); err == nil {
		trigger = parsed
	}
	if parsed, err := flow.Parse(definition); err == nil {
		definition = parsed
	}
	var err error
	if tidy.Trigger, err = portable.Plain(trigger); err != nil {
		return tidy, err
	}
	tidy.Definition, err = portable.Plain(definition)
	return tidy, err
}

func secretsOf(actions []*automation.Action, key string) []string {
	if known := actionOf(actions, &flow.Step{Kind: flow.Action, Action: key}); known != nil {
		return known.Secrets
	}
	return nil
}

func (a *Automation) portable(actions []*automation.Action, index *keyIndex) (portableAutomation, error) {
	written := portableAutomation{Key: a.Key, Name: a.Name, Description: a.Description, RecordType: a.RecordType}
	var err error
	if written.Trigger, err = portable.Plain(a.Trigger); err != nil {
		return written, err
	}
	if written.Definition, err = portable.Plain(a.Definition); err != nil {
		return written, err
	}
	if trigger, ok := written.Trigger.(map[string]any); ok {
		swap(trigger, triggerLinks, false, index.keyOf)
	}
	swapSegments(written.Trigger, index.keyOf)
	swapSegments(written.Definition, index.keyOf)
	eachAction(written.Definition, func(action string, config map[string]any) {
		for _, name := range secretsOf(actions, action) {
			delete(config, name)
			delete(config, configuredFlag(name))
		}
		swap(config, actionLinks, false, index.keyOf)
	})
	return written, nil
}

func (portableAutomations) Export(ctx context.Context) (any, error) {
	index, err := loadIndex(ctx)
	if err != nil {
		return nil, err
	}
	actions, err := automation.Actions(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := allAutomations(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(stored, func(left, right Automation) int {
		return cmp.Or(left.CreatedAt.Compare(right.CreatedAt.Time), strings.Compare(left.ID, right.ID))
	})
	exported := make([]portableAutomation, len(stored))
	for at := range stored {
		if exported[at], err = stored[at].portable(actions, index); err != nil {
			return nil, err
		}
	}
	return exported, nil
}

func reconcile(ctx context.Context, content any) ([]planned, *keyIndex, error) {
	declared, issue := configuration.ParseSection[[]portableAutomation](content)
	if issue != nil {
		return nil, nil, fault.New(fault.Validation, "", issue.Message)
	}
	index, err := loadIndex(ctx)
	if err != nil {
		return nil, nil, err
	}
	actions, err := automation.Actions(ctx)
	if err != nil {
		return nil, nil, err
	}
	stored, err := allAutomations(ctx)
	if err != nil {
		return nil, nil, err
	}
	plans := make([]planned, len(declared))
	for at := range declared {
		proposed, err := declared[at].tidy()
		if err != nil {
			return nil, nil, err
		}
		plan := &plans[at]
		plan.proposed, plan.item = proposed, configuration.NewItem(section, itemKind, proposed.Key, proposed.Name)
		place := slices.IndexFunc(stored, func(known Automation) bool { return known.Key == proposed.Key })
		if place < 0 {
			plan.created()
			continue
		}
		plan.current = &stored[place]
		known, err := plan.current.portable(actions, index)
		if err != nil {
			return nil, nil, err
		}
		plan.compared(&known)
	}
	return plans, index, nil
}

func foreign(found [][2]string, known map[string]bool) (paths []string) {
	for _, id := range found {
		if !known[id[1]] {
			paths = append(paths, id[0])
		}
	}
	return paths
}

func foreignMessage(paths []string) string {
	return fmt.Sprintf("references by id that may not exist in this organization (users, incoming webhooks, records): %s; it is installed as a draft and must be reviewed before publishing",
		strings.Join(paths, ", "))
}

func (p *planned) created() {
	changes := p.proposed.snapshot().New()
	if unknown := foreign(p.proposed.ids(), nil); len(unknown) > 0 {
		p.item = p.item.Conflicting(changes, codeNotPortable, foreignMessage(unknown), true)
		return
	}
	p.item = p.item.Created(changes)
}

func (p *planned) compared(known *portableAutomation) {
	changes := configuration.Diff(known.snapshot(), p.proposed.snapshot())
	ids := map[string]bool{}
	for _, id := range known.ids() {
		ids[id[1]] = true
	}
	unknown := foreign(p.proposed.ids(), ids)
	switch {
	case p.current.RecordType != p.proposed.RecordType:
		p.item = p.item.Conflicting(changes, codeTypeMismatch,
			fmt.Sprintf("the organization already has this automation for %s and the package defines it for %s", p.current.RecordType, p.proposed.RecordType), false)
	case len(changes) > 0 && len(unknown) > 0:
		p.item = p.item.Conflicting(changes, codeNotPortable, foreignMessage(unknown), true)
	default:
		p.item = p.item.Compared(changes)
	}
}

func (portableAutomations) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plans, _, err := reconcile(ctx, content)
	return configuration.ItemsOf(plans, func(plan *planned) configuration.Item { return plan.item }), err
}

func (portableAutomations) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	plans, index, err := reconcile(ctx, run.Content)
	if err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	actions, err := automation.Actions(ctx)
	if err != nil {
		return err
	}
	for at := range plans {
		plan := &plans[at]
		if plan.current != nil {
			run.Applied.Resolve(recordType, plan.proposed.Key, plan.current.ID)
		}
		if !run.Decisions.Executes(&plan.item) {
			continue
		}
		written, err := plan.installed(actions, index.idOf(run.Applied), scope.UserID, run.Applied.At)
		if err != nil {
			return err
		}
		save := automationRows.Insert
		if plan.current != nil {
			save = automationRows.Update
		}
		if err := save(ctx, tx, written); err != nil {
			return err
		}
		run.Applied.Resolve(recordType, plan.proposed.Key, written.ID)
	}
	return nil
}

func (p *planned) installed(actions []*automation.Action, translate lookup, userID string, at time.Time) (*Automation, error) {
	now := clock.Moment{Time: at}
	written := &Automation{
		ID: clock.NewID(), Key: p.proposed.Key, RecordType: p.proposed.RecordType, Status: draft, CreatedBy: &userID, CreatedAt: now,
	}
	var previous *flow.Definition
	if p.current != nil {
		*written = *p.current
		previous = &p.current.Definition
	}
	written.Name, written.Description, written.UpdatedBy, written.UpdatedAt = p.proposed.Name, p.proposed.Description, &userID, now
	var missing []string
	trigger, isObject := p.proposed.Trigger.(map[string]any)
	if isObject {
		missing = missingLinks(trigger, triggerLinks, translate)
		swap(trigger, triggerLinks, true, translate)
	}
	eachAction(p.proposed.Definition, func(_ string, config map[string]any) {
		missing = append(missing, missingLinks(config, actionLinks, translate)...)
		swap(config, actionLinks, true, translate)
	})
	missing = append(missing, swapSegments(p.proposed.Trigger, translate)...)
	missing = append(missing, swapSegments(p.proposed.Definition, translate)...)
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, refused("the package references items that were not installed: " + strings.Join(slices.Compact(missing), ", "))
	}
	parsed, err := automation.ParseTrigger(p.proposed.Trigger)
	if err != nil {
		return nil, refused("is invalid: " + err.Error())
	}
	definition, err := flow.Parse(p.proposed.Definition)
	if err != nil {
		return nil, refused("is invalid: " + err.Error())
	}
	written.Trigger, written.Definition = *parsed, *definition
	restoreFlags(actions, &written.Definition, previous)
	return written, nil
}

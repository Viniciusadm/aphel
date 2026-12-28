package agents

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/ai"
	"aphel/module"
	"aphel/organization"
)

type toolInfo struct {
	Key         string             `json:"key"`
	Label       string             `json:"label"`
	Description string             `json:"description"`
	Effect      module.Effect      `json:"effect"`
	Permission  *access.Permission `json:"permission"`
	Assisted    bool               `json:"runs_in_assisted_mode"`
	Customers   bool               `json:"for_customers"`
}

func toolLabel(entry *module.OperationEntry, key, locale string) string {
	if entry == nil {
		return key
	}
	return cmp.Or(entry.Spec.Labels.In(locale), strings.TrimSpace(entry.Spec.Description), key)
}

func toolCatalog(ctx context.Context) ([]toolInfo, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	tools, err := ai.Tools(ctx)
	if err != nil {
		return nil, err
	}
	shown := make([]toolInfo, len(tools))
	for index, entry := range tools {
		shown[index] = toolInfo{
			Key: entry.Key, Label: toolLabel(entry, entry.Key, profile.Locale), Description: entry.Spec.Description, Effect: entry.Spec.Effect,
			Assisted: entry.Spec.Effect == module.Reads && !entry.Spec.Party, Customers: entry.Spec.Party,
		}
		if entry.Spec.Permission != "" {
			shown[index].Permission = &entry.Spec.Permission
		}
	}
	slices.SortStableFunc(shown, func(left, right toolInfo) int { return cmp.Compare(left.Label, right.Label) })
	return shown, nil
}

func granted(ctx context.Context, agent *Agent, allows func(*module.Spec) bool) (ai.Toolbox, error) {
	tools, err := ai.Tools(ctx)
	return slices.DeleteFunc(tools, func(entry *module.OperationEntry) bool {
		return !slices.Contains(agent.Tools, entry.Key) || !allows(&entry.Spec)
	}), err
}

func forReading(spec *module.Spec) bool { return !spec.Party && spec.Effect == module.Reads }

func forWorking(spec *module.Spec) bool { return !spec.Party }

func forCustomers(spec *module.Spec) bool { return spec.Party }

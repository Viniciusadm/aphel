package wasm_runtime

import (
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/record"
	"aphel/records"
)

const codeManaged = "record_managed"

type managedPolicy struct {
	Owner      string            `json:"owner"`
	OwnerName  string            `json:"owner_name"`
	RecordType string            `json:"record_type"`
	WhenField  *string           `json:"when_field"`
	Create     manifest.Audience `json:"create"`
	Delete     manifest.Audience `json:"delete"`
	Archive    manifest.Audience `json:"archive"`
	Fields     []string          `json:"fields"`
}

func managedPolicies(ctx context.Context) ([]managedPolicy, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	policies := []managedPolicy{}
	for _, plugin := range current.Plugins {
		for _, known := range plugin.Manifest.ManagedRecords {
			policies = append(policies, managedPolicy{
				plugin.Key, plugin.Manifest.Name, known.RecordType, known.WhenField, known.Create, known.Delete, known.Archive, append([]string{}, known.Fields...),
			})
		}
	}
	return policies, nil
}

type rule struct {
	*manifest.ManagedRecord
	owner, name string
}

func rulesFor(ctx context.Context, kind string) ([]rule, error) {
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() {
		return nil, err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	var rules []rule
	for _, plugin := range current.Plugins {
		if scope.Plugin() == plugin.Key {
			continue
		}
		for index := range plugin.Manifest.ManagedRecords {
			if known := &plugin.Manifest.ManagedRecords[index]; known.RecordType == kind {
				rules = append(rules, rule{known, plugin.Key, plugin.Manifest.Name})
			}
		}
	}
	return rules, nil
}

func byPerson(ctx context.Context) bool {
	scope, err := access.From(ctx)
	return err == nil && slices.Contains([]string{"user", "api_token", access.AutomationService}, change.ActorOf(scope).Kind)
}

func present(value any) bool {
	switch known := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(known) != ""
	case []any:
		return len(known) > 0
	}
	return true
}

func (r *rule) applies(snapshots ...*record.Snapshot) bool {
	if r.WhenField == nil {
		return true
	}
	return slices.ContainsFunc(snapshots, func(known *record.Snapshot) bool {
		if known == nil {
			return false
		}
		value, given := known.Values[*r.WhenField]
		if !given {
			value = known.Custom[*r.WhenField]
		}
		return present(value)
	})
}

func (r *rule) refuse(operation string, fields ...string) error {
	return &fault.Error{
		Kind: fault.Conflict, Code: codeManaged, Message: "this record is kept by " + r.name + " and cannot be changed here",
		Details: map[string]any{"owner": r.owner, "owner_name": r.name, "operation": operation, "fields": append([]string{}, fields...)},
	}
}

func checkManaged(ctx context.Context, tx *database.Tx, write *record.Write) error {
	rules, err := rulesFor(ctx, write.Entity.Type)
	if err != nil || len(rules) == 0 {
		return err
	}
	state := records.Described(tx, write.Record)
	proposed := state.Proposed
	if proposed == nil {
		proposed = &record.Snapshot{Values: write.Values}
	}
	person := byPerson(ctx)
	for _, known := range rules {
		if write.Mode == record.Creating {
			applies := known.applies(proposed)
			if applies && known.Create == manifest.Owner {
				return known.refuse("create")
			}
			if applies && person && known.WhenField != nil {
				return known.refuse("create", *known.WhenField)
			}
			continue
		}
		if !person || !known.applies(state.Before, proposed) {
			continue
		}
		changed, err := changedFields(write, state.Before, proposed)
		if err != nil {
			return err
		}
		if locked := slices.DeleteFunc(changed, func(field string) bool { return !known.Locks(field) }); len(locked) > 0 {
			return known.refuse("update", locked...)
		}
	}
	return nil
}

func changedFields(write *record.Write, before, proposed *record.Snapshot) ([]string, error) {
	var changed []string
	for _, one := range write.Changes {
		changed = append(changed, one.Field)
	}
	if before != nil {
		for _, section := range [][2]record.Values{{before.Values, proposed.Values}, {before.Custom, proposed.Custom}} {
			differences, err := change.Between(section[0], section[1])
			if err != nil {
				return nil, err
			}
			for _, difference := range differences {
				if _, given := section[1][difference.Field]; given && (present(difference.Old) || present(difference.New)) {
					changed = append(changed, difference.Field)
				}
			}
		}
	}
	slices.Sort(changed)
	return slices.Compact(changed), nil
}

func guardRemoval(operation string, audience func(*manifest.ManagedRecord) manifest.Audience) record.RemoveHook {
	return func(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
		rules, err := rulesFor(ctx, entity.Type)
		if err != nil {
			return err
		}
		rules = slices.DeleteFunc(rules, func(known rule) bool { return audience(known.ManagedRecord) != manifest.Owner })
		if len(rules) == 0 {
			return nil
		}
		before := records.Described(tx, subject).Before
		if before == nil {
			if before, err = records.Locked(ctx, tx, entity, subject.ID); err != nil {
				return err
			}
		}
		for _, known := range rules {
			if known.applies(before) {
				return known.refuse(operation)
			}
		}
		return nil
	}
}

func archiveAudience(known *manifest.ManagedRecord) manifest.Audience { return known.Archive }

var managedHooks = &record.Hooks{
	Priority:   5,
	Validating: checkManaged,
	Deleting:   guardRemoval("delete", func(known *manifest.ManagedRecord) manifest.Audience { return known.Delete }),
	Archiving:  guardRemoval("archive", archiveAudience),
	Restored:   guardRemoval("restore", archiveAudience),
}

func reservedBy(ctx context.Context, kind string) (string, error) {
	rules, err := rulesFor(ctx, kind)
	for _, known := range rules {
		if known.WhenField == nil && known.Create == manifest.Owner {
			return known.name, err
		}
	}
	return "", err
}

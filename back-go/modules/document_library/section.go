package document_library

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/modules/document_library/reading"
	"aphel/payload"
	"aphel/portable"
)

const (
	sectionKey   = "document_types"
	kindItem     = "document_type"
	rulesItem    = "document_owner_rules"
	mostKinds    = 300
	sectionPlace = 75
)

type packaged struct {
	_     payload.Strict
	Kinds []reading.Written    `json:"types,default"`
	Rules *[]reading.OwnerRule `json:"owner_rules,omitempty"`
}

var section = &portable.Section[packaged]{Name: sectionKey, Place: sectionPlace, Read: export, Check: check, Steps: steps}

func export(ctx context.Context) (any, error) {
	kinds, err := everyKind(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := storedOwnerRules(ctx)
	if err != nil || len(kinds)+len(rules) == 0 {
		return nil, err
	}
	content := &packaged{Kinds: make([]reading.Written, len(kinds))}
	for index := range kinds {
		content.Kinds[index] = kinds[index].Written()
	}
	if len(rules) > 0 {
		content.Rules = &rules
	}
	return content, nil
}

func check(ctx context.Context, _ *configuration.Package, content packaged, issues *portable.Issues) error {
	known, err := knownKinds(ctx)
	if err != nil {
		return err
	}
	if len(content.Kinds) > mostKinds {
		issues.Add("types", "too_many_types", fmt.Sprintf("a package can have at most %d document types", mostKinds))
	}
	keys := map[string]bool{}
	for index := range content.Kinds {
		at := "types." + strconv.Itoa(index) + "."
		issues.Key(content.Kinds[index].Key, at+"key", keys)
		for _, problem := range content.Kinds[index].Check(known) {
			issues.Add(at+problem.Field, "invalid_document_type", problem.Message)
		}
	}
	if content.Rules != nil {
		for _, problem := range reading.CheckOwnerRules(*content.Rules, known) {
			issues.Add("owner_"+problem.Field, "invalid_owner_rule", problem.Message)
		}
	}
	return nil
}

func snapshot(written *reading.Written) (properties configuration.Snapshot, err error) {
	values := map[string]any{}
	if err := payload.Convert(written, &values); err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		properties = append(properties, configuration.Property{Name: name, Value: values[name]})
	}
	for _, name := range []string{"validity_days", "rules", "extraction", "portal_roles", "request_assignee_field", "request_service", "tracking_field"} {
		if _, given := values[name]; !given {
			properties = append(properties, configuration.Property{Name: name})
		}
	}
	return properties, nil
}

func steps(ctx context.Context, _ *configuration.Package, content packaged, _ time.Time) ([]portable.Step, error) {
	kinds, err := everyKind(ctx)
	if err != nil {
		return nil, err
	}
	var planned []portable.Step
	for index := range content.Kinds {
		step, err := kindStep(kinds, &content.Kinds[index])
		if err != nil {
			return nil, err
		}
		planned = append(planned, step)
	}
	if content.Rules == nil {
		return planned, nil
	}
	stored, err := storedOwnerRules(ctx)
	if err != nil {
		return nil, err
	}
	rules := *content.Rules
	var changes []configuration.Change
	if !slices.Equal(stored, rules) {
		changes = []configuration.Change{{Property: "owner_rules", Current: stored, Proposed: rules}}
	}
	item := configuration.NewItem(sectionKey, rulesItem, rulesItem, "Folder owner rules").Compared(changes)
	return append(planned, portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		return replaceOwnerRules(ctx, tx, reading.TidyOwnerRules(rules))
	}}), nil
}

func kindStep(kinds []reading.Kind, written *reading.Written) (step portable.Step, err error) {
	if written.Extraction.Empty() {
		written.Extraction = nil
	}
	proposed, err := snapshot(written)
	if err != nil {
		return step, err
	}
	item := configuration.NewItem(sectionKey, kindItem, written.Key, written.Name)
	id, save := clock.NewID(), kindTable.Insert
	if at := slices.IndexFunc(kinds, func(kind reading.Kind) bool { return kind.Key == written.Key }); at >= 0 {
		before := kinds[at].Written()
		current, err := snapshot(&before)
		if err != nil {
			return step, err
		}
		id, save, item = kinds[at].ID, kindTable.Update, item.Compared(configuration.Diff(current, proposed))
	} else {
		item = item.Created(proposed.New())
	}
	return portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		return save(ctx, tx, written.Kind(id))
	}}, nil
}

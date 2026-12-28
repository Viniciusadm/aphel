package proposals

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/portable"
)

const (
	sectionKey     = "proposals.templates"
	invalidSection = "invalid_section"
	listField      = "templates"
)

var section = &portable.Section[any]{Name: sectionKey, Place: 230, Read: exported, Check: checkSection, Steps: steps}

func (t *template) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: t.Name}, {Name: "description", Value: t.Description}, {Name: "body", Value: t.Body},
		{Name: "is_active", Value: t.Active}, {Name: "is_default", Value: t.Default},
	}
}

func exported(ctx context.Context) (any, error) {
	known, err := listTemplates(ctx, true)
	if err != nil || len(known) == 0 {
		return nil, err
	}
	written := make([]map[string]any, len(known))
	for index := range known {
		written[index] = map[string]any{"key": known[index].Key}
		for _, property := range known[index].snapshot() {
			written[index][property.Name] = property.Value
		}
	}
	return map[string]any{listField: written}, nil
}

func listOf(content any) ([]any, bool) {
	whole, _ := content.(map[string]any)
	list, valid := whole[listField].([]any)
	return list, valid
}

func proposed(entry any) *template {
	values, _ := entry.(map[string]any)
	text := func(name string) string {
		written, _ := values[name].(string)
		return written
	}
	description := text("description")
	made := &template{Key: strings.TrimSpace(text("key")), Name: strings.TrimSpace(text("name")), Description: tidy(&description), Body: text("body"), Active: true}
	if active, given := values["is_active"].(bool); given {
		made.Active = active
	}
	made.Default, _ = values["is_default"].(bool)
	return made
}

func checkSection(ctx context.Context, _ *configuration.Package, content any, issues *portable.Issues) error {
	list, valid := listOf(content)
	if !valid {
		issues.Add(listField, invalidSection, "templates must be a list")
		return nil
	}
	known, err := variables(ctx)
	if err != nil {
		return err
	}
	keys, defaults := map[string]bool{}, 0
	for index, entry := range list {
		path := fmt.Sprintf("%s[%d]", listField, index)
		if _, object := entry.(map[string]any); !object {
			issues.Add(path, invalidSection, "must be an object")
			continue
		}
		made := proposed(entry)
		if keys[made.Key] {
			issues.Add(path+".key", configuration.CodeDuplicatedKey, fmt.Sprintf("the key %s appears more than once", made.Key))
		}
		keys[made.Key] = true
		if made.Default {
			defaults++
		}
		for _, problem := range made.problems() {
			issues.Add(path+"."+problem.Field, codeInvalid, problem.Message)
		}
		for _, problem := range parse(made.Body).check(known) {
			issues.Add(path+".body", codeInvalid, problem.String())
		}
	}
	if defaults > 1 {
		issues.Add(listField, "multiple_defaults", "only one template can be the default")
	}
	return nil
}

func steps(ctx context.Context, _ *configuration.Package, content any, _ time.Time) ([]portable.Step, error) {
	list, _ := listOf(content)
	stored, err := listTemplates(ctx, true)
	if err != nil {
		return nil, err
	}
	known := make(map[string]*template, len(stored))
	for index := range stored {
		known[stored[index].Key] = &stored[index]
	}
	planned := make([]portable.Step, len(list))
	for index, entry := range list {
		made := proposed(entry)
		current := known[made.Key]
		item := configuration.NewItem(sectionKey, "template", made.Key, made.Name)
		if current == nil {
			item = item.Created(nil)
		} else {
			item = item.Compared(configuration.Diff(current.snapshot(), made.snapshot()))
		}
		planned[index] = portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
			if made.Default {
				for other := range stored {
					stored[other].Default = stored[other].Default && &stored[other] == current
				}
			}
			switch {
			case current == nil:
				return made.insert(ctx, tx)
			case made.same(current):
				return nil
			}
			made.ID, made.CreatedBy, made.CreatedAt = current.ID, current.CreatedBy, current.CreatedAt
			return made.update(ctx, tx, current)
		}}
	}
	return planned, nil
}

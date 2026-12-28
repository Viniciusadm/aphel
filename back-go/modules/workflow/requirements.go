package workflow

import (
	"context"
	"maps"
	"strings"

	contract "aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/record"
	"aphel/records"
)

const (
	codeRequirementsMissing      = "stage_requirements_missing"
	codeRequirementsInaccessible = "stage_requirements_inaccessible"
)

type requirement struct {
	key     string
	problem string
}

func requirementsOf(from, to *contract.PipelineStage) []requirement {
	var wanted []requirement
	seen := map[string]bool{}
	add := func(keys []string, problem string) {
		for _, key := range keys {
			if !seen[key] {
				seen[key] = true
				wanted = append(wanted, requirement{key, problem})
			}
		}
	}
	if from != nil {
		add(from.ExitRequired, "is required to leave the stage "+from.Name)
	}
	add(to.EntryRequired, "is required to enter the stage "+to.Name)
	return wanted
}

func filled(value any) bool {
	switch known := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(known) != ""
	case []any:
		return len(known) > 0
	case []string:
		return len(known) > 0
	case map[string]any:
		return len(known) > 0
	}
	return true
}

func missingRequirements(wanted []requirement, values, custom record.Values) []requirement {
	var missing []requirement
	for _, entry := range wanted {
		value, given := values[entry.key]
		if !given {
			value = custom[entry.key]
		}
		if !filled(value) {
			missing = append(missing, entry)
		}
	}
	return missing
}

func refuseMissing(set *fields.Set, missing []requirement) error {
	var problems []fault.Violation
	blocked := false
	for _, entry := range missing {
		known := set.Find(entry.key)
		if known == nil {
			continue
		}
		problem := entry.problem
		if known.Access != fields.Editable {
			problem += " but the field is hidden or read-only for you"
			blocked = true
		}
		problems = append(problems, fault.Violation{Field: entry.key, Message: problem})
	}
	if len(problems) == 0 {
		return nil
	}
	refused := fault.Fields("the stage requires fields that are empty", problems...)
	refused.Code = codeRequirementsMissing
	if blocked {
		refused.Code, refused.Message = codeRequirementsInaccessible, "the stage requires fields that are empty and that you cannot fill"
	}
	return refused
}

func checkRequirements(ctx context.Context, tx *database.Tx, write *record.Write) error {
	moved := contract.ChangeOf(write)
	if moved == nil || idIn(moved.To) == "" {
		return nil
	}
	known, err := stagesByID(joining(ctx, tx), idIn(moved.To), idIn(moved.From))
	if err != nil {
		return err
	}
	to := known[idIn(moved.To)]
	if to == nil {
		return nil
	}
	wanted := requirementsOf(known[idIn(moved.From)], to)
	if len(wanted) == 0 {
		return nil
	}
	missing := missingRequirements(wanted, write.Values, customValues(tx, write))
	if len(missing) == 0 {
		return nil
	}
	set, err := fields.Visible(ctx, write.Entity)
	if err != nil {
		return err
	}
	return refuseMissing(set, missing)
}

func customValues(tx *database.Tx, write *record.Write) record.Values {
	values := record.Values{}
	if state := records.StateOf(tx, write.Record); state != nil && state.Proposed != nil {
		maps.Copy(values, state.Proposed.Custom)
	}
	for _, changed := range write.Changes {
		if key, custom := strings.CutPrefix(changed.Field, fields.CustomPath("")); custom {
			values[key] = changed.New
		}
	}
	return values
}

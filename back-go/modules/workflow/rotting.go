package workflow

import (
	"fmt"

	contract "aphel/contracts/workflow"
	"aphel/field"
	"aphel/record"
)

const itself = "{record}"

var stagnation = record.Addition{Trait: contract.Staged, Derive: rottingFields}

func rottingFields(entity *record.Entity) ([]record.Field, error) {
	mapping, staged := contract.MappingOf(entity)
	if !staged || !mapping.Rotting {
		return nil, nil
	}
	expression := map[string]string{}
	wanted := []string{mapping.StageField, mapping.EnteredAtField}
	active := ""
	if mapping.StateField != nil && mapping.ActiveState != nil {
		wanted = append(wanted, *mapping.StateField)
	}
	for _, key := range wanted {
		known := entity.Field(key)
		if known == nil {
			return nil, fmt.Errorf("workflow rotting requires a declared system field %s", key)
		}
		expression[key] = known.Expression(itself)
	}
	if len(wanted) > 2 {
		active = fmt.Sprintf(" AND %s = CONVERT(X'%x' USING utf8mb4) COLLATE utf8mb4_unicode_ci", expression[*mapping.StateField], *mapping.ActiveState)
	}
	entered := expression[mapping.EnteredAtField]
	source := fmt.Sprintf("FROM workflow_stages rot_ps WHERE rot_ps.id = %s AND rot_ps.rotting_days IS NOT NULL%s", expression[mapping.StageField], active)
	derived := []record.Field{
		{Key: contract.DaysInStageField, Labels: field.Localized("Days in stage", "Dias na etapa"), Type: field.Number,
			Computed: "TIMESTAMPDIFF(DAY, " + entered + ", UTC_TIMESTAMP(6))"},
		{Key: contract.IsRottingField, Labels: field.Localized("Stalled in stage", "Parada na etapa"), Type: field.Checkbox,
			Computed: "EXISTS (SELECT 1 " + source + " AND " + entered + " <= DATE_SUB(UTC_TIMESTAMP(6), INTERVAL rot_ps.rotting_days DAY))"},
		{Key: contract.RottingAtField, Labels: field.Localized("Stalled since", "Parada desde"), Type: field.DateTime,
			Computed: "SELECT DATE_ADD(" + entered + ", INTERVAL rot_ps.rotting_days DAY) " + source},
	}
	for _, added := range derived {
		if entity.Field(added.Key) != nil {
			return nil, fmt.Errorf("workflow computed field %s is already declared", added.Key)
		}
	}
	return derived, nil
}

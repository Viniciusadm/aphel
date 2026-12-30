package scoring

import (
	"aphel/field"
	"aphel/record"
	"fmt"
	"strings"
)

func scoreFields(entity *record.Entity) ([]record.Field, error) {
	if entity.Field(scoreField) != nil {
		return nil, fmt.Errorf("the scoring field is already declared")
	}
	return []record.Field{{
		Key: scoreField, Labels: field.Localized("Score", "Pontuação"), Type: field.Number,
		Computed: "SELECT COALESCE(sc_rs.score, 0) FROM scoring_models sc_m LEFT JOIN record_scores sc_rs ON sc_rs.model_id = sc_m.id AND sc_rs.record_id = {record}.id " +
			"WHERE sc_m.primary_record_type = '" + strings.ReplaceAll(entity.Type, "'", "") + "' AND sc_m.is_active = TRUE LIMIT 1",
	}}, nil
}

package assistant

import "aphel/contracts/ai"

func shape(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": append([]string{}, required...)}
}

func ownTools() []ai.Tool {
	words := map[string]any{"type": "string"}
	condition := shape(map[string]any{"field": words, "operator": words, "value": map[string]any{}}, "field", "operator")
	return []ai.Tool{
		{Name: "list_record_types", Description: `Lists the kinds of records the user can read (companies, contacts, deals, custom objects...), with the key to use in the other tools`, Input: shape(map[string]any{})},
		{Name: "describe_fields", Description: `Lists the fields of a kind of record: key, label, type, options of select fields and whether the user can change it. Call it before filtering or changing records of that kind`, Input: shape(map[string]any{"record_type": words}, "record_type")},
		{Name: "search_records", Description: `Finds records of one kind. ` + "`" + `text` + "`" + ` searches names and documents (CNPJ/CPF with or without punctuation). ` + "`" + `conditions` + "`" + ` filter by field key with an operator (eq, neq, contains, in, not_in, is_empty, is_not_empty, gt, gte, lt, lte, between); select options may be given by label and checkboxes as true/false. ` + "`" + `fields` + "`" + ` picks up to 6 field keys to show. Returns at most 20 records and the total`, Input: shape(map[string]any{
			"record_type": words, "text": words, "conditions": map[string]any{"type": "array", "items": condition},
			"fields": map[string]any{"type": "array", "items": words}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": mostFound},
		}, "record_type")},
		{Name: "get_record", Description: `Reads one record with every field the user can see, by label`, Input: shape(map[string]any{"record_type": words, "id": words}, "record_type", "id")},
		{Name: updateTool, Description: `Changes fields of one record. ` + "`" + `changes` + "`" + ` maps field keys to new values (select by label, checkbox as true/false, dates as DD/MM/YYYY, users by name or email, null to clear). Nothing is saved until the user confirms the summary this tool sends; tell the user to confirm with the buttons`, Input: shape(map[string]any{
			"record_type": words, "id": words, "changes": map[string]any{"type": "object"},
		}, "record_type", "id", "changes")},
	}
}

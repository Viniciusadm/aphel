package query

import (
	"encoding/json"
	"errors"
	"strings"

	"aphel/clock"
	"aphel/payload"
)

const (
	deepest        = 4
	mostConditions = 50
	mostValues     = 100
	mostSorts      = 3
	longestSearch  = 100
	mostDays       = 3650
)

type Filter struct {
	Op         string
	Conditions []Filter

	Field    string
	Operator Operator
	Value    any

	Related string
	Inner   *Filter
	None    bool
}

var errFilter = errors.New("data did not match any variant of untagged enum Filter")

func (f *Filter) Accept(content any) error {
	parsed, err := ParseFilter(content)
	if err == nil {
		*f = *parsed
	}
	return err
}

func (f *Filter) UnmarshalJSON(written []byte) error {
	parsed, err := ReadFilter(written)
	if err == nil && parsed != nil {
		*f = *parsed
	}
	return err
}

func (Archived) Choices() []string { return []string{"exclude", "include", "only"} }

func ParseFilter(content any) (*Filter, error) {
	members, ok := content.(map[string]any)
	if !ok {
		return nil, errFilter
	}
	if filter := parseGroup(members); filter != nil {
		return filter, nil
	}
	if filter := parseCondition(members); filter != nil {
		return filter, nil
	}
	if filter := parseRelated(members); filter != nil {
		return filter, nil
	}
	return nil, errFilter
}

func ReadFilter(written []byte) (*Filter, error) {
	var content any
	if err := payload.Decode(written, &content); err != nil {
		return nil, err
	}
	if content == nil {
		return nil, nil
	}
	return ParseFilter(content)
}

func only(members map[string]any, names ...string) bool {
	known := 0
	for _, name := range names {
		if _, given := members[name]; given {
			known++
		}
	}
	return known == len(members)
}

func parseGroup(members map[string]any) *Filter {
	op, _ := members["op"].(string)
	items, ok := members["conditions"].([]any)
	if !ok || op != "and" && op != "or" || !only(members, "op", "conditions") {
		return nil
	}
	group := &Filter{Op: op, Conditions: make([]Filter, 0, len(items))}
	for _, item := range items {
		child, err := ParseFilter(item)
		if err != nil {
			return nil
		}
		group.Conditions = append(group.Conditions, *child)
	}
	return group
}

func parseCondition(members map[string]any) *Filter {
	name, named := members["field"].(string)
	written, _ := members["operator"].(string)
	operator := Operator(written)
	if !named || !operator.Known() || !only(members, "field", "operator", "value") {
		return nil
	}
	return &Filter{Field: name, Operator: operator, Value: members["value"]}
}

func parseRelated(members map[string]any) *Filter {
	related, ok := members["related"].(map[string]any)
	if !ok || !only(members, "related") || !only(related, "relationship", "filter", "none") {
		return nil
	}
	relationship, named := related["relationship"].(string)
	none, isFlag := related["none"].(bool)
	if _, given := related["none"]; !named || given && !isFlag {
		return nil
	}
	inner, err := ParseFilter(related["filter"])
	if err != nil {
		return nil
	}
	return &Filter{Related: relationship, Inner: inner, None: none}
}

func (f Filter) MarshalJSON() ([]byte, error) {
	switch {
	case f.Op != "":
		return json.Marshal(struct {
			Op         string   `json:"op"`
			Conditions []Filter `json:"conditions"`
		}{f.Op, append([]Filter{}, f.Conditions...)})
	case f.Inner != nil:
		type related struct {
			Relationship string  `json:"relationship"`
			Filter       *Filter `json:"filter"`
			None         bool    `json:"none,omitempty"`
		}
		return json.Marshal(map[string]related{"related": {f.Related, f.Inner, f.None}})
	}
	return json.Marshal(struct {
		Field    string   `json:"field"`
		Operator Operator `json:"operator"`
		Value    any      `json:"value,omitempty"`
	}{f.Field, f.Operator, f.Value})
}

func And(filters ...Filter) *Filter { return &Filter{Op: "and", Conditions: filters} }

func Or(filters ...Filter) *Filter { return &Filter{Op: "or", Conditions: filters} }

func Where(field string, operator Operator, value any) *Filter {
	return &Filter{Field: field, Operator: operator, Value: value}
}

func (f *Filter) savedIDs(found []string) []string {
	for index := range f.Conditions {
		found = f.Conditions[index].savedIDs(found)
	}
	if f.Operator == InSavedFilter {
		if id, problem := singleID(f.Value); problem == "" {
			found = append(found, id)
		}
	}
	return found
}

type Sort struct {
	Field      string `json:"field"`
	Descending bool   `json:"-"`
}

func (s Sort) MarshalJSON() ([]byte, error) {
	direction := "asc"
	if s.Descending {
		direction = "desc"
	}
	return json.Marshal(map[string]string{"field": s.Field, "direction": direction})
}

type SortRequest struct {
	_         payload.Strict
	Field     string    `json:"field"`
	Direction Direction `json:"direction,default"`
}

func (r SortRequest) sort() Sort { return Sort{Field: r.Field, Descending: r.Direction == Descending} }

func SortsOf(requests []SortRequest) []Sort {
	sorts := make([]Sort, len(requests))
	for index, request := range requests {
		sorts[index] = request.sort()
	}
	return sorts
}

func (s *Sort) Accept(content any) error {
	var form SortRequest
	if err := payload.Convert(content, &form); err != nil {
		return err
	}
	*s = form.sort()
	return nil
}

func (s *Sort) UnmarshalJSON(written []byte) error {
	var content any
	if err := payload.Decode(written, &content); err != nil {
		return err
	}
	return s.Accept(content)
}

func ParseSort(written string) []Sort {
	var sorts []Sort
	for item := range strings.SplitSeq(written, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, descending := strings.CutPrefix(item, "-")
		if !descending {
			name = strings.TrimPrefix(item, "+")
		}
		sorts = append(sorts, Sort{name, descending})
	}
	return sorts
}

type Archived string

const (
	WithoutArchived Archived = "exclude"
	WithArchived    Archived = "include"
	OnlyArchived    Archived = "only"
)

type Query struct {
	Filter   *Filter
	Sort     []Sort
	Search   string
	Archived Archived
	Offset   int
	Limit    int
}

func ByID(ids ...string) *Query {
	values := make([]any, len(ids))
	for index, id := range ids {
		values[index] = id
	}
	return &Query{Filter: Where("id", In, values), Archived: WithArchived, Limit: len(ids)}
}

func singleID(value any) (id, problem string) {
	written, _ := value.(string)
	id, ok := clock.ParseID(strings.TrimSpace(written))
	if !ok {
		return "", "must be a valid id"
	}
	return id, ""
}

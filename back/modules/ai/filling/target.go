package filling

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"aphel/administration"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/aifields"
	"aphel/contracts/party"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	mostChoices        = 200
	longestDescription = 400
	emailScheme        = "email"
	phoneScheme        = "phone"
)

type choice struct {
	ID          string  `json:"id"`
	Label       string  `json:"name"`
	Description *string `json:"description"`
}

type target struct {
	rule    Rule
	label   string
	kind    field.Type
	choices []choice
	about   string
	schemes []string
}

func (t *target) choice(id string) *choice {
	if position := slices.IndexFunc(t.choices, func(known choice) bool { return known.ID == id }); position >= 0 {
		return &t.choices[position]
	}
	return nil
}

func textOf(values record.Values, key string) string {
	switch found := values[key].(type) {
	case string:
		return strings.TrimSpace(found)
	case *string:
		return strings.TrimSpace(value(found))
	}
	return ""
}

func textsOf(values record.Values, keys []string) []string {
	var found []string
	for _, key := range keys {
		if written := textOf(values, key); written != "" {
			found = append(found, written)
		}
	}
	return found
}

func recordChoices(ctx context.Context, kind string) ([]choice, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	rows, _, err := records.Rows(ctx, kind, &query.Query{Archived: query.WithoutArchived, Limit: mostChoices})
	if err != nil {
		return nil, err
	}
	var found []choice
	for _, row := range rows {
		id, title := textOf(row, "id"), ai.TitleOf(entity, row)
		if id == "" || title == nil {
			continue
		}
		offered := choice{ID: id, Label: *title}
		if parts := textsOf(row, entity.FreeText); parts != nil {
			for index := range parts {
				parts[index] = text.Truncate(parts[index], longestDescription)
			}
			described := strings.Join(parts, " | ")
			offered.Description = &described
		}
		found = append(found, offered)
	}
	return found, nil
}

func teamChoices(ctx context.Context) ([]choice, error) {
	teams, err := administration.AllTeams(ctx)
	found := make([]choice, len(teams))
	for index, team := range teams {
		found[index] = choice{ID: team.ID, Label: team.Name}
	}
	return found, err
}

func schemesOf(registry *record.Registry, kind string) []string {
	entity := registry.Find(kind)
	if entity == nil {
		return nil
	}
	points, _ := party.PointsOf(entity)
	var schemes []string
	for _, known := range points.Identifiers {
		schemes = append(schemes, known.Scheme)
	}
	if points.Fields(party.Email) != nil {
		schemes = append(schemes, emailScheme)
	}
	if points.Fields(party.Phone) != nil {
		schemes = append(schemes, phoneScheme)
	}
	return slices.Compact(schemes)
}

func (t *target) prepare(ctx context.Context, registry *record.Registry, known *fields.Resolved) (usable bool, err error) {
	switch t.rule.Kind {
	case aifields.Extract:
		return true, nil
	case aifields.Identify:
		if known.Type == field.Record {
			t.about, t.schemes = known.Config.Target, schemesOf(registry, known.Config.Target)
		}
		return t.schemes != nil, nil
	}
	switch known.Type {
	case field.Select:
		for _, option := range known.Options {
			if option.Active {
				t.choices = append(t.choices, choice{ID: option.Value, Label: option.Label})
			}
		}
	case field.Team:
		t.choices, err = teamChoices(ctx)
	case field.Record:
		if known.Config.Target != "" {
			t.choices, err = recordChoices(ctx, known.Config.Target)
		}
	}
	return len(t.choices) > 0, err
}

func targetsOf(ctx context.Context, set *fields.Set, rules []Rule, locale string) ([]target, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var found []target
	for _, rule := range rules {
		known := set.Active(rule.Field)
		if known == nil {
			continue
		}
		next := target{rule: rule, label: labelOf(known, locale), kind: known.Type}
		usable, err := next.prepare(ctx, registry, known)
		if err != nil {
			return nil, err
		}
		if usable {
			found = append(found, next)
		}
	}
	return found, nil
}

func (t *target) labelFor(ctx context.Context, value any) *string {
	written, textual := value.(string)
	if !textual {
		switch known := value.(type) {
		case float64:
			label := decimalText(known)
			return &label
		case int64, uint64:
			number, err := payload.Encode(value)
			if err != nil {
				return nil
			}
			label := string(number)
			return &label
		}
		return nil
	}
	if known := t.choice(written); known != nil {
		return &known.Label
	}
	if t.schemes == nil {
		return &written
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return &written
	}
	titles, err := titlesOf(ctx, t.about, []string{id})
	if err != nil {
		return nil
	}
	return titles[id]
}

func titlesOf(ctx context.Context, kind string, ids []string) (map[string]*string, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	rows, _, err := records.Rows(ctx, kind, query.ByID(ids...))
	titles := make(map[string]*string, len(rows))
	for _, row := range rows {
		titles[textOf(row, "id")] = ai.TitleOf(entity, row)
	}
	return titles, err
}

func decimalText(number float64) string {
	written := strconv.FormatFloat(number, 'f', -1, 64)
	if strings.Contains(written, ".") {
		return written
	}
	return written + ".0"
}

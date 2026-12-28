package assignment

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	contract "aphel/contracts/assignment"
	"aphel/fault"
	"aphel/native"
	"aphel/query"
	"aphel/record"
)

const (
	byMembers   = "members"
	byRoute     = "route"
	byFallback  = "fallback"
	byFieldTeam = "field_team"
	byNobody    = "unassigned"
	away        = "away"
	inactive    = "inactive"
	customKey   = "custom_fields"
)

type selection struct {
	Kind  string `json:"selection"`
	Route *int   `json:"route_index"`
}

func (r *Rule) selects(values []string) selection {
	if r.Routing == nil {
		return selection{Kind: byMembers}
	}
	if index := slices.IndexFunc(r.Routing.Routes, func(route Route) bool { return route.matches(values) }); index >= 0 {
		return selection{byRoute, &index}
	}
	switch {
	case r.Routing.Fallback == toMembers:
		return selection{Kind: byFallback}
	case r.Routing.Fallback == toFieldTeam && len(values) > 0:
		return selection{Kind: byFieldTeam}
	}
	return selection{Kind: byNobody}
}

func flatten(item record.Values) map[string]any {
	values := maps.Clone(item)
	delete(values, customKey)
	custom, _ := item[customKey].(map[string]any)
	for key, value := range custom {
		if _, known := values[key]; !known {
			values[key] = value
		}
	}
	return values
}

func scalarTexts(value any, texts []string) []string {
	switch value := value.(type) {
	case string:
		return append(texts, strings.ToLower(strings.TrimSpace(value)))
	case json.Number:
		return append(texts, value.String())
	case bool:
		return append(texts, strconv.FormatBool(value))
	case []any:
		for _, item := range value {
			texts = scalarTexts(item, texts)
		}
	case map[string]any:
		for _, key := range []string{"value", "id", "key"} {
			texts = scalarTexts(value[key], texts)
		}
	}
	return texts
}

func (r *Rule) routed(values map[string]any) ([]string, error) {
	if r.Routing == nil || values[r.Routing.Field] == nil {
		return nil, nil
	}
	written, err := json.Marshal(values[r.Routing.Field])
	if err != nil {
		return nil, err
	}
	reader := json.NewDecoder(bytes.NewReader(written))
	reader.UseNumber()
	var plain any
	if err := reader.Decode(&plain); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(scalarTexts(plain, nil), func(text string) bool { return text == "" }), nil
}

type person struct {
	id     string
	name   string
	active bool
}

type recipient struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	weight uint32
}

type skippedMember struct {
	UserID string  `json:"user_id"`
	Name   *string `json:"name"`
	Reason string  `json:"reason"`
}

type pool struct {
	selection
	members []recipient
	skipped []skippedMember
}

func (p *pool) users() []string {
	ids := make([]string, len(p.members))
	for index, member := range p.members {
		ids[index] = member.UserID
	}
	return ids
}

func (r *Rule) chosen(ctx context.Context, picked *selection, values []string) (ids []string, known map[string]person, err error) {
	known = map[string]person{}
	joined := func(team string) error {
		people, err := teamPeople(ctx, team)
		for _, found := range people {
			ids, known[found.id] = append(ids, found.id), found
		}
		return err
	}
	switch picked.Kind {
	case byFieldTeam:
		for _, team := range values {
			if err := joined(team); err != nil {
				return nil, nil, err
			}
		}
		if len(ids) == 0 {
			picked.Kind = byNobody
		}
	case byMembers, byFallback:
		for _, member := range r.Members {
			ids = append(ids, member.UserID)
		}
	case byRoute:
		route := r.Routing.Routes[*picked.Route]
		ids = slices.Clone(route.UserIDs)
		if route.TeamID != nil {
			err = joined(*route.TeamID)
		}
	}
	return ids, known, err
}

func (r *Rule) pool(ctx context.Context, values map[string]any, at time.Time) (*pool, error) {
	routed, err := r.routed(values)
	if err != nil {
		return nil, err
	}
	resolved := &pool{selection: r.selects(routed), skipped: []skippedMember{}}
	ids, known, err := r.chosen(ctx, &resolved.selection, routed)
	if err != nil {
		return nil, err
	}
	unknown := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return known[id].id != "" })
	found, err := peopleByID(ctx, unknown)
	if err != nil {
		return nil, err
	}
	maps.Copy(known, found)
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		member, user := r.member(id), known[id]
		weight, reason := uint32(leastWeight), ""
		if member != nil {
			weight = member.Weight
		}
		switch {
		case !user.active:
			reason = inactive
		case member != nil && member.awayAt(at):
			reason = away
		}
		if reason == "" {
			resolved.members = append(resolved.members, recipient{id, user.name, weight})
			continue
		}
		skipped := skippedMember{UserID: id, Reason: reason}
		if user.id != "" {
			skipped.Name = &user.name
		}
		resolved.skipped = append(resolved.skipped, skipped)
	}
	return resolved, nil
}

type candidate struct {
	user     string
	weight   uint32
	sequence uint64
	credit   int64
	load     int64
}

func pick(strategy Strategy, candidates []candidate, sequence uint64) int {
	if len(candidates) == 0 {
		return -1
	}
	order := func(left, right *candidate) int { return cmp.Compare(left.sequence, right.sequence) }
	total := int64(0)
	switch strategy {
	case leastLoaded:
		order = func(left, right *candidate) int {
			return cmp.Or(cmp.Compare(left.load, right.load), cmp.Compare(left.sequence, right.sequence))
		}
	case weighted:
		for index := range candidates {
			total += int64(max(candidates[index].weight, leastWeight))
		}
		for index := range candidates {
			known := &candidates[index]
			known.credit = min(max(known.credit, -total), total) + int64(max(known.weight, leastWeight))
		}
		order = func(left, right *candidate) int {
			return cmp.Or(cmp.Compare(right.credit, left.credit), cmp.Compare(left.sequence, right.sequence))
		}
	}
	best := 0
	for index := range candidates {
		if order(&candidates[index], &candidates[best]) < 0 {
			best = index
		}
	}
	chosen := &candidates[best]
	chosen.credit -= total
	chosen.sequence = sequence
	chosen.load++
	return best
}

func ownerField(entity *record.Entity, column string) *record.Field {
	if column == "" {
		return nil
	}
	index := slices.IndexFunc(entity.Fields, func(known record.Field) bool { return known.Column == column })
	if index < 0 {
		return nil
	}
	return &entity.Fields[index]
}

func (r *Rule) loads(ctx context.Context, users []string) (map[string]int64, error) {
	if r.Strategy != leastLoaded || len(users) == 0 {
		return nil, nil
	}
	entity, err := native.EntityOf(ctx, r.RecordType)
	if err != nil {
		return nil, err
	}
	if entity.OwnerColumn == "" {
		return nil, fault.New(fault.Validation, "", "the assignment target has no owner")
	}
	owner := entity.OwnerColumn
	if known := ownerField(entity, owner); known != nil {
		owner = known.Key
	}
	conditions := []query.Filter{*query.Where(owner, query.In, anyOf(users))}
	if mapping, declared := contract.WorkloadOf(entity); declared && len(mapping.ActiveStates) > 0 {
		conditions = append(conditions, *query.Where(mapping.StateField, query.In, anyOf(mapping.ActiveStates)))
	}
	for _, open := range contract.OpenFieldsOf(entity) {
		conditions = append(conditions, *query.Where(open, query.IsEmpty, nil))
	}
	found, err := query.RunAggregate(access.With(ctx, access.System()), &query.Aggregate{
		Type: r.RecordType, Filter: query.And(conditions...), Groups: []query.GroupBy{{Field: owner}}, Limit: new(uint32(len(users))),
	})
	if err != nil {
		return nil, err
	}
	if found.Truncated {
		return nil, fault.New(fault.Configuration, "", "assignment workload aggregation was truncated")
	}
	loads := map[string]int64{}
	for _, row := range found.Rows {
		if user := row.Groups[0].Value; user != nil && row.Values[0] != nil {
			loads[*user] = row.Values[0].IntPart()
		}
	}
	return loads, nil
}

func anyOf(texts []string) []any {
	values := make([]any, len(texts))
	for index, text := range texts {
		values[index] = text
	}
	return values
}

type counter struct {
	sequence uint64
	credit   int64
}

func candidatesOf(members []recipient, counters map[string]counter, loads map[string]int64) []candidate {
	candidates := make([]candidate, len(members))
	for index, member := range members {
		known := counters[member.UserID]
		candidates[index] = candidate{member.UserID, member.weight, known.sequence, known.credit, loads[member.UserID]}
	}
	return candidates
}

type position struct {
	Position int `json:"position"`
	recipient
}

type simulation struct {
	selection
	Recipients []position      `json:"recipients"`
	Skipped    []skippedMember `json:"skipped"`
}

func (r *Rule) simulate(ctx context.Context, values map[string]any, count int, at time.Time) (*simulation, error) {
	resolved, err := r.pool(ctx, values, at)
	if err != nil {
		return nil, err
	}
	shown := &simulation{selection: resolved.selection, Recipients: []position{}, Skipped: resolved.skipped}
	if len(resolved.members) == 0 {
		return shown, nil
	}
	users := resolved.users()
	counters, err := countersOf(ctx, r.ID, users)
	if err != nil {
		return nil, err
	}
	loads, err := r.loads(ctx, users)
	if err != nil {
		return nil, err
	}
	candidates := candidatesOf(resolved.members, counters, loads)
	for turn := range count {
		chosen := pick(r.Strategy, candidates, r.Sequence+uint64(turn)+1)
		shown.Recipients = append(shown.Recipients, position{turn + 1, resolved.members[chosen]})
	}
	return shown, nil
}

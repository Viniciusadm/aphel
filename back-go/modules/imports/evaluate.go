package imports

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/contracts/imports"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/party"
	"aphel/record"
)

type rowError struct {
	Field   *string `json:"field"`
	Column  *string `json:"column"`
	Message string  `json:"message"`
}

func (r *rowError) describe() string {
	switch {
	case r.Column != nil:
		return *r.Column + ": " + r.Message
	case r.Field != nil:
		return *r.Field + ": " + r.Message
	}
	return r.Message
}

type pending struct {
	key      string
	custom   bool
	multiple bool
	column   *string
	cell     *cell
}

type planned struct {
	native, custom, relations record.Values
	pending                   []pending
	errors, missing           []rowError
}

func (p *planned) text(key string) string {
	written, _ := p.native[key].(string)
	return strings.TrimSpace(written)
}

func (p *planned) has(key string) bool {
	return p.native[key] != nil || p.custom[key] != nil || slices.ContainsFunc(p.pending, func(known pending) bool { return known.key == key })
}

func (p *planned) set(known *pending, id string) {
	relation, linked := strings.CutPrefix(known.key, relationPrefix)
	switch {
	case linked && known.multiple:
		ids, _ := p.relations[relation].([]any)
		if !slices.Contains(ids, any(id)) {
			p.relations[relation] = append(ids, id)
		}
	case linked:
		p.relations[relation] = id
	case known.custom:
		p.custom[known.key] = id
	default:
		p.native[known.key] = id
	}
}

func (p *planned) body() record.Values {
	body := record.Values{}
	for key, value := range p.native {
		body[key] = value
	}
	if len(p.custom) > 0 {
		body[fields.CustomPrefix] = p.custom
	}
	if len(p.relations) > 0 {
		body["relations"] = p.relations
	}
	return body
}

type evaluator struct {
	*surroundings
	job  *job
	zone *time.Location
}

func (e *evaluator) header(index int) *string {
	if index < 0 || index >= len(e.job.Headers) {
		return nil
	}
	return &e.job.Headers[index]
}

func (e *evaluator) column(key string) *string {
	return e.header(slices.IndexFunc(e.job.Mapping, func(mapped *string) bool { return mapped != nil && *mapped == key }))
}

func splitLabels(text string) []string {
	var labels []string
	for label := range strings.FieldsFuncSeq(text, func(letter rune) bool { return strings.ContainsRune(";|\n", letter) }) {
		if label = strings.TrimSpace(label); label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	return labels
}

func (e *evaluator) plan(cells []string) *planned {
	plan := &planned{native: record.Values{}, custom: record.Values{}, relations: record.Values{}}
	for index, mapped := range e.job.Mapping {
		if mapped == nil {
			continue
		}
		raw := ""
		if index < len(cells) {
			raw = cells[index]
		}
		if known := find(e.targets, *mapped); known != nil && known.relation() {
			labels := []string{strings.TrimSpace(raw)}
			if known.Multiple {
				labels = splitLabels(raw)
			}
			for _, label := range labels {
				if label != "" {
					plan.pending = append(plan.pending, pending{known.Key, false, known.Multiple, e.header(index), &cell{lookup: byRecordLabel, text: label, target: *known.RelationTarget}})
				}
			}
			continue
		}
		if known := e.set.Active(*mapped); known != nil {
			e.accept(plan, known, *mapped, raw, e.header(index))
		}
	}
	e.require(plan)
	return plan
}

func (e *evaluator) accept(plan *planned, known *fields.Resolved, key, raw string, column *string) {
	found, err := coerce(known.Definition, raw, e.zone)
	if err == nil && found != nil && found.lookup == noLookup {
		_, err = known.Definition.Parse(found.value)
	}
	switch {
	case err != nil:
		plan.errors = append(plan.errors, rowError{&key, column, err.Error()})
	case found == nil:
	case found.lookup != noLookup:
		plan.pending = append(plan.pending, pending{key, known.Custom(), false, column, found})
	case known.Custom():
		plan.custom[key] = found.value
	default:
		plan.native[key] = found.value
	}
}

func (e *evaluator) require(plan *planned) {
	for index := range e.targets {
		known := &e.targets[index]
		if !known.Required || plan.has(known.Key) || known.SatisfiedBy != nil && plan.has(*known.SatisfiedBy) {
			continue
		}
		if !slices.ContainsFunc(plan.errors, func(found rowError) bool { return *found.Field == known.Key }) {
			plan.missing = append(plan.missing, rowError{&known.Key, e.column(known.Key), "is required"})
		}
	}
}

func isRowError(err error) bool {
	switch fault.From(err).Kind {
	case fault.Validation, fault.Forbidden, fault.NotFound, fault.Conflict:
		return true
	}
	return false
}

func describe(err error) string {
	known := fault.From(err)
	if len(known.Fields) == 0 {
		if known.Code == "" {
			return known.Error()
		}
		return known.Message
	}
	written := make([]string, len(known.Fields))
	for index, problem := range known.Fields {
		written[index] = problem.Field + " " + problem.Message
	}
	return strings.Join(written, ", ")
}

func (e *evaluator) errorsFrom(err error) []rowError {
	var known *fault.Error
	if !errors.As(err, &known) || len(known.Fields) == 0 || known.Code != "" {
		return []rowError{{Message: describe(err)}}
	}
	found := make([]rowError, len(known.Fields))
	for index, problem := range known.Fields {
		key := strings.TrimPrefix(problem.Field, fields.CustomPrefix+".")
		found[index] = rowError{&key, e.column(key), problem.Message}
	}
	return found
}

func (e *evaluator) duplicate(plan *planned) string {
	entity, key := e.set.Entity, e.job.Options.DuplicateKey
	columns := columnsOf(key, entity)
	if key == imports.ByDomain {
		for index := range entity.Fields {
			if known := &entity.Fields[index]; known.Type == field.URL && known.Computed == "" {
				columns = append(columns, known.Key)
			}
		}
	}
	position := slices.IndexFunc(columns, func(column string) bool { return plan.text(column) != "" })
	if position < 0 {
		return ""
	}
	raw := plan.text(columns[position])
	switch key {
	case imports.ByEmail:
		raw, _ = field.NormalizeEmail(raw)
	case imports.ByPhone:
		raw, _ = field.NormalizePhone(raw, "BR")
	case imports.ByDomain:
		raw = party.NormalizeDomain(raw)
	case imports.ByDocument:
		normalized, valid := documentMask(entity.Field(columns[position])).Normalize(raw)
		if raw = normalized; !valid {
			raw = ""
		}
	}
	return raw
}

type creation struct{ title, domain string }

type memory struct {
	found     map[cell]string
	creations map[string]*creation
}

func newMemory() *memory { return &memory{found: map[cell]string{}, creations: map[string]*creation{}} }

func (m *memory) look(ctx context.Context, wanted *cell, remember bool) (string, error) {
	key := *wanted
	if key.value = nil; wanted.lookup == byRecordLabel {
		key.text = imports.NormalizeLabel(wanted.text)
	}
	if id, known := m.found[key]; known {
		return id, nil
	}
	var id string
	var err error
	switch wanted.lookup {
	case byMemberEmail:
		id, err = memberByEmail(ctx, wanted.text)
	case byTeamName:
		id, err = teamByName(ctx, wanted.text)
	default:
		id, err = recordByLabel(ctx, wanted.target, wanted.text)
		remember = remember || id != ""
	}
	if err == nil && (remember || wanted.lookup != byRecordLabel) {
		m.found[key] = id
	}
	return id, err
}

func (m *memory) created(wanted *cell, id string) {
	m.found[cell{lookup: byRecordLabel, text: imports.NormalizeLabel(wanted.text), target: wanted.target}] = id
}

func (e *evaluator) resolve(ctx context.Context, plan *planned, known *memory, writing bool) error {
	waiting := plan.pending
	plan.pending = nil
	slices.SortStableFunc(waiting, func(a, b pending) int { return rank(a.cell.lookup) - rank(b.cell.lookup) })
	for index := range waiting {
		one := &waiting[index]
		id, err := known.look(ctx, one.cell, writing)
		if err != nil {
			return err
		}
		if id != "" {
			plan.set(one, id)
			continue
		}
		refuse := func(message string) { plan.errors = append(plan.errors, rowError{&one.key, one.column, message}) }
		switch one.cell.lookup {
		case byMemberEmail:
			refuse("no active member has the email " + one.cell.text)
			continue
		case byTeamName:
			refuse("no team is named " + one.cell.text)
			continue
		}
		creation, err := e.creation(ctx, known, one.cell.target)
		if err != nil {
			return err
		}
		if creation == nil {
			refuse(fmt.Sprintf("no %s matches %q", one.cell.target, one.cell.text))
			continue
		}
		if !writing {
			continue
		}
		id, err = creation.write(ctx, one.cell)
		switch {
		case err == nil:
			known.created(one.cell, id)
			plan.set(one, id)
		case isRowError(err):
			refuse("the " + one.cell.target + " could not be created: " + describe(err))
		default:
			return err
		}
	}
	return nil
}

func rank(wanted lookup) int {
	if wanted == byRecordLabel {
		return 1
	}
	return 0
}

func (e *evaluator) creation(ctx context.Context, known *memory, kind string) (*creation, error) {
	if !e.job.Options.CreateMissing {
		return nil, nil
	}
	if found, decided := known.creations[kind]; decided {
		return found, nil
	}
	found, err := creationOf(ctx, kind)
	if err == nil {
		known.creations[kind] = found
	}
	return found, err
}

func creationOf(ctx context.Context, kind string) (*creation, error) {
	entity, err := requireImportable(ctx, kind)
	if err != nil {
		if isRowError(err) {
			return nil, nil
		}
		return nil, err
	}
	policy, err := imports.PolicyOf(entity)
	if err != nil || !policy.LabelCreation {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	writable := func(key string) bool {
		known := set.Active(key)
		return known != nil && !known.Custom() && editable(known)
	}
	if entity.Title == "" || !writable(entity.Title) || slices.ContainsFunc(set.Fields, func(known fields.Resolved) bool {
		return known.Usable() && known.Definition.Required && known.Definition.Key != entity.Title
	}) {
		return nil, nil
	}
	found := &creation{title: entity.Title}
	for _, key := range columnsOf(imports.ByDomain, entity) {
		if found.domain == "" && writable(key) {
			found.domain = key
		}
	}
	return found, nil
}

func (c *creation) write(ctx context.Context, wanted *cell) (string, error) {
	label := strings.TrimSpace(wanted.text)
	body := record.Values{c.title: label}
	if c.domain != "" && len(strings.Fields(label)) == 1 {
		if domain := party.NormalizeDomain(label); domain != "" {
			body[c.domain] = domain
		}
	}
	return createRecord(ctx, wanted.target, body)
}

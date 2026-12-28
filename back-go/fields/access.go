package fields

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/record"
)

type Access string

const (
	Hidden   Access = "hidden"
	ReadOnly Access = "read_only"
	Editable Access = "editable"

	CodeNotAccessible = "field_not_accessible"
	CodeReadOnly      = "field_read_only"

	NotAccessible = "is not accessible"
	IsReadOnly    = "is read-only"

	hiddenValue  = "[hidden]"
	CustomPrefix = "custom_fields"
)

type rule struct {
	field  string
	key    string
	system bool
	access Access
}

const restrictable = "(fd.is_required = FALSE OR (fd.is_system = FALSE AND JSON_EXTRACT(fd.config, '$.default_value') IS NOT NULL " +
	"AND JSON_TYPE(JSON_EXTRACT(fd.config, '$.default_value')) <> 'NULL'))"

func loadRules(ctx context.Context, q database.Querier, kind string) (map[string][]rule, error) {
	rules := map[string][]rule{}
	_, err := database.All(ctx, q, func(row database.Row) (found rule, err error) {
		var role string
		err = row.Scan(&role, &found.field, &found.key, &found.system, &found.access)
		rules[role] = append(rules[role], found)
		return found, err
	}, "SELECT r.`key`, fp.field_id, fd.`key`, fd.is_system, fp.access FROM field_permissions fp JOIN roles r ON r.id = fp.role_id "+
		"JOIN field_definitions fd ON fd.id = fp.field_id WHERE fp.record_type = ? AND "+restrictable, kind)
	return rules, err
}

type Policy struct {
	entity *record.Entity
	byID   map[string]Access
	byKey  map[string]Access
	system map[string]bool
}

func Unrestricted(scope *access.Scope) bool {
	return scope.Everything() || scope.RoleKey == access.AdminRole
}

func PolicyFor(ctx context.Context, scope *access.Scope, entity *record.Entity) (*Policy, error) {
	if Unrestricted(scope) {
		return &Policy{entity: entity}, nil
	}
	return PolicyOfRole(ctx, scope.RoleKey, entity)
}

func PolicyOfRole(ctx context.Context, role string, entity *record.Entity) (*Policy, error) {
	rules, err := remembered(ctx, entity.Type, func(known *catalog) map[string]cached[map[string][]rule] { return known.rules }, loadRules)
	if err != nil {
		return nil, err
	}
	return newPolicy(entity, rules[role]), nil
}

func StrictestPolicy(ctx context.Context, entity *record.Entity) (*Policy, error) {
	rules, err := remembered(ctx, entity.Type, func(known *catalog) map[string]cached[map[string][]rule] { return known.rules }, loadRules)
	if err != nil {
		return nil, err
	}
	var every []rule
	for _, known := range rules {
		every = append(every, known...)
	}
	slices.SortFunc(every, func(left, right rule) int { return cmp.Compare(right.access, left.access) })
	return newPolicy(entity, every), nil
}

func newPolicy(entity *record.Entity, rules []rule) *Policy {
	policy := &Policy{entity: entity, byID: map[string]Access{}, byKey: map[string]Access{}, system: map[string]bool{}}
	for _, known := range rules {
		if known.access == Editable || entity.IsLocked(known.key) {
			continue
		}
		policy.byID[known.field], policy.byKey[known.key] = known.access, known.access
		policy.system[known.key] = known.system
	}
	return policy
}

func (p *Policy) Restricts() bool { return len(p.byID) > 0 }

func (p *Policy) For(ctx context.Context, known *Resolved) Access {
	stored := cmp.Or(p.byID[known.ID], Editable)
	derived := known.IsFormula() || known.System != nil && (known.System.Computed != "" || known.System.OwnerManaged && !mayManage(ctx, p.entity, known.System))
	switch {
	case derived && stored != Hidden:
		return ReadOnly
	case derived:
		return Hidden
	case LockedAccess(p.entity, known):
		return Editable
	}
	return stored
}

func LockedAccess(entity *record.Entity, known *Resolved) bool {
	if known.System != nil {
		return known.System.Required || entity.IsLocked(known.Key)
	}
	return known.Required && known.Config.Default == nil
}

func mayManage(ctx context.Context, entity *record.Entity, known *record.Field) bool {
	execution := change.From(ctx).Execution
	if execution == nil {
		return false
	}
	owner, _, _ := strings.Cut(entity.Type, ".")
	switch execution.ExecutorKind {
	case change.PluginExecutor:
		return execution.Executor == owner
	case change.ModuleExecutor:
		return slices.Contains(known.Writers, execution.Executor)
	}
	return false
}

func (p *Policy) Key(key string) Access { return cmp.Or(p.byKey[key], Editable) }

func (p *Policy) Path(path string) Access {
	key, _, _ := strings.Cut(strings.TrimPrefix(path, CustomPrefix+"."), ".")
	return p.Key(key)
}

func (p *Policy) HiddenKeys(system bool) []string {
	var hidden []string
	for key, known := range p.byKey {
		if known == Hidden && p.system[key] == system {
			hidden = append(hidden, key)
		}
	}
	slices.Sort(hidden)
	return hidden
}

type attempts struct{ hidden, readOnly fault.Problems }

func (a *attempts) refuse(access Access, path string) {
	switch access {
	case Hidden:
		a.hidden.Check(path, NotAccessible)
	case ReadOnly:
		a.readOnly.Check(path, IsReadOnly)
	}
}

func (a *attempts) failure() error {
	if len(a.hidden) > 0 {
		return refused(CodeNotAccessible, "the role of the user cannot see these fields", a.hidden)
	}
	if len(a.readOnly) > 0 {
		return refused(CodeReadOnly, "the role of the user cannot change these fields", a.readOnly)
	}
	return nil
}

func (a Access) Check(path string) error {
	var refusals attempts
	refusals.refuse(a, path)
	return refusals.failure()
}

func (s *Set) Require(keys ...string) error {
	var refusals attempts
	for _, key := range keys {
		if s.Hides(key) {
			refusals.refuse(Hidden, key)
		}
	}
	return refusals.failure()
}

func refused(code, message string, problems fault.Problems) error {
	SortProblems(problems)
	failure := fault.Fields(message, problems...)
	failure.Code = code
	return failure
}

func SortProblems(problems fault.Problems) {
	slices.SortStableFunc(problems, func(left, right fault.Violation) int { return cmp.Compare(left.Field, right.Field) })
}

func QueryFailure(message string, problems fault.Problems) error {
	if len(problems) == 0 {
		return nil
	}
	says := func(text string) bool {
		return slices.ContainsFunc(problems, func(known fault.Violation) bool { return known.Message == text })
	}
	failure := fault.Fields(message, problems...)
	if says(NotAccessible) {
		failure = fault.Fields("the role of the user cannot see these fields", problems...)
		failure.Code = CodeNotAccessible
	} else if says(IsReadOnly) {
		failure.Code = CodeReadOnly
	}
	return failure
}

func (p *Policy) CheckWrites(provided []string, changes []change.Field) error {
	var refusals attempts
	for _, key := range provided {
		known := p.Key(key)
		if known == Hidden || slices.ContainsFunc(changes, func(changed change.Field) bool { return changed.Field == key }) {
			refusals.refuse(known, key)
		}
	}
	return refusals.failure()
}

func CheckManaged(ctx context.Context, entity *record.Entity, provided []string, changes []change.Field) error {
	var refusals attempts
	for _, changed := range changes {
		known := entity.Field(changed.Field)
		if known != nil && known.OwnerManaged && slices.Contains(provided, known.Key) && !mayManage(ctx, entity, known) {
			refusals.refuse(ReadOnly, known.Key)
		}
	}
	return refusals.failure()
}

func (p *Policy) MaskChanges(changes []change.Field) {
	for index := range changes {
		if p.Path(changes[index].Field) == Hidden {
			changes[index].Old, changes[index].New = hiddenValue, hiddenValue
		}
	}
}

func (p *Policy) MaskPayload(event string, payload map[string]any) {
	action := event[strings.LastIndexByte(event, '.')+1:]
	changed, isChange := strings.CutSuffix(action, "_changed")
	hidesChange := isChange && p.Key(changed) == Hidden
	for key, value := range payload {
		masked := p.Key(key) == Hidden
		switch key {
		case "changes":
			p.maskItems(value)
			masked = false
		case "old", "new", "from", "to":
			masked = masked || hidesChange
		}
		if masked {
			payload[key] = hiddenValue
		}
	}
}

func (p *Policy) MaskEvent(event string, written json.RawMessage) (json.RawMessage, error) {
	if !p.Restricts() {
		return written, nil
	}
	reader := json.NewDecoder(bytes.NewReader(written))
	reader.UseNumber()
	var payload any
	if err := reader.Decode(&payload); err != nil {
		return nil, err
	}
	members, isObject := payload.(map[string]any)
	if !isObject {
		return written, nil
	}
	p.MaskPayload(event, members)
	return json.Marshal(members)
}

func (p *Policy) maskItems(changes any) {
	items, _ := changes.([]any)
	for _, item := range items {
		changed, _ := item.(map[string]any)
		path, _ := changed["field"].(string)
		if path == "" || p.Path(path) != Hidden {
			continue
		}
		for _, side := range []string{"old", "new"} {
			if _, present := changed[side]; present {
				changed[side] = hiddenValue
			}
		}
	}
}

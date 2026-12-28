package approvals

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/portable"
	"aphel/record"
)

const (
	sectionKey   = "approval_policies"
	sectionItem  = "approval_policy"
	reference    = "approvals.policy"
	mostPackaged = 100
)

type packageStep struct {
	_         payload.Strict
	Name      *string `json:"name,omitempty"`
	Approver  string  `json:"approver"`
	UserEmail *string `json:"user_email,omitempty"`
	RoleKey   *string `json:"role_key,omitempty"`
	Rule      string  `json:"rule,default"`
}

func (p *packageStep) Defaults() { p.Rule = string(anyone) }

type packagePolicy struct {
	_             payload.Strict
	Key           string        `json:"key"`
	Name          string        `json:"name"`
	Description   *string       `json:"description,omitempty"`
	RecordType    string        `json:"record_type"`
	Moment        string        `json:"moment"`
	TargetStage   *string       `json:"target_stage,omitempty"`
	ConditionKind string        `json:"condition_kind,default"`
	Filter        any           `json:"condition_filter,default,omitempty"`
	Formula       *string       `json:"condition_formula,omitempty"`
	Locked        []string      `json:"locked_fields,default,omitempty"`
	DueHours      *uint32       `json:"due_hours,omitempty"`
	Active        bool          `json:"is_active,default"`
	Steps         []packageStep `json:"steps"`
}

func (p *packagePolicy) Defaults() { p.ConditionKind, p.Active = string(always), true }

var section = &portable.Section[[]packagePolicy]{Name: sectionKey, Place: 210, Read: export, Check: check, Steps: plannedSteps}

func (p *packagePolicy) draft() *draft {
	written := &draft{
		key: p.Key, name: p.Name, recordType: p.RecordType, moment: p.Moment, description: p.Description, formula: p.Formula,
		condition: conditionKind(p.ConditionKind), filter: p.Filter, locked: p.Locked, active: p.Active, steps: make([]sentStep, len(p.Steps)),
	}
	if p.DueHours != nil {
		hours := int64(*p.DueHours)
		written.dueHours = &hours
	}
	return written
}

func (p *packagePolicy) snapshot() configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: p.Name}, {Name: "description", Value: p.Description}, {Name: "record_type", Value: p.RecordType}, {Name: "moment", Value: p.Moment},
		{Name: "target_stage", Value: p.TargetStage}, {Name: "condition_kind", Value: p.ConditionKind}, {Name: "condition_filter", Value: p.Filter},
		{Name: "condition_formula", Value: p.Formula}, {Name: "locked_fields", Value: append([]string{}, p.Locked...)}, {Name: "due_hours", Value: p.DueHours},
		{Name: "is_active", Value: p.Active}, {Name: "steps", Value: p.Steps},
	}
}

type surroundingKeys struct {
	*configuration.Index
	roles, emails map[string]string
}

func loadKeys(ctx context.Context) (*surroundingKeys, error) {
	index, err := configuration.LoadIndex(ctx, crm.Pipeline, crm.PipelineStage)
	if err != nil {
		return nil, err
	}
	known := &surroundingKeys{Index: index}
	if known.roles, err = roleKeys(ctx); err != nil {
		return nil, err
	}
	known.emails, err = memberEmails(ctx)
	return known, err
}

func holder(known map[string]string, matches func(string) bool) *string {
	for _, id := range slices.Sorted(maps.Keys(known)) {
		if matches(known[id]) {
			return &id
		}
	}
	return nil
}

func (k *surroundingKeys) role(key *string) *string {
	if key == nil {
		return nil
	}
	return holder(k.roles, func(known string) bool { return known == strings.TrimSpace(*key) })
}

func (k *surroundingKeys) user(email *string) *string {
	if email == nil {
		return nil
	}
	return holder(k.emails, func(known string) bool { return strings.EqualFold(known, strings.TrimSpace(*email)) })
}

func (k *surroundingKeys) portable(known *policy) (packagePolicy, error) {
	written := packagePolicy{
		Key: known.Key, Name: known.Name, Description: known.Description, RecordType: known.RecordType, Moment: string(known.Moment),
		ConditionKind: string(known.ConditionKind), Formula: known.Formula, Locked: known.Locked, Active: known.Active, Steps: make([]packageStep, len(known.Steps)),
	}
	if known.TargetID != nil {
		if key := k.Key(crm.PipelineStage, *known.TargetID); key != "" {
			key = strings.Replace(key, "/", ".", 1)
			written.TargetStage = &key
		}
	}
	if known.DueHours != nil {
		hours := uint32(*known.DueHours)
		written.DueHours = &hours
	}
	for index, one := range known.Steps {
		added := packageStep{Name: one.Name, Approver: string(one.Kind), Rule: string(one.Rule)}
		if one.UserID != nil {
			added.UserEmail = among(k.emails, *one.UserID)
		}
		if one.RoleID != nil {
			added.RoleKey = among(k.roles, *one.RoleID)
		}
		written.Steps[index] = added
	}
	if known.Filter == nil {
		return written, nil
	}
	plain, err := portable.Plain(known.Filter)
	written.Filter = plain
	return written, err
}

func export(ctx context.Context) (any, error) {
	stored, err := policiesOf(ctx, "", nil)
	if err != nil || len(stored) == 0 {
		return nil, err
	}
	keys, err := loadKeys(ctx)
	if err != nil {
		return nil, err
	}
	exported := make([]packagePolicy, len(stored))
	for index := range stored {
		if exported[index], err = keys.portable(&stored[index]); err != nil {
			return nil, err
		}
	}
	return exported, nil
}

type checking struct {
	keys             *surroundingKeys
	pipelines, whole map[string]bool
	objects          []portable.Object
}

func check(ctx context.Context, whole *configuration.Package, entries []packagePolicy, issues *portable.Issues) error {
	if len(entries) > mostPackaged {
		issues.Add("", "too_many_approval_policies", fmt.Sprintf("a package can have at most %d approval policies", mostPackaged))
	}
	keys, err := loadKeys(ctx)
	if err != nil {
		return err
	}
	c := &checking{keys: keys, objects: portable.CustomObjects(whole).Objects}
	if c.pipelines, err = configuration.PackageReferenceKeys(ctx, whole, crm.Pipeline); err != nil {
		return err
	}
	if c.whole, err = configuration.PackageReferenceKeys(ctx, whole, crm.PipelineStage); err != nil {
		return err
	}
	for key := range c.whole {
		pipeline, _, _ := strings.Cut(key, "/")
		c.pipelines[pipeline] = true
	}
	seen := map[string]bool{}
	for place := range entries {
		var own portable.Issues
		own.Key(entries[place].Key, "key", seen)
		if err := c.entry(ctx, &entries[place], &own); err != nil {
			return err
		}
		*issues = append(*issues, configuration.Under(strconv.Itoa(place), own)...)
	}
	return nil
}

func (c *checking) packaged(kind string) bool {
	return slices.ContainsFunc(c.objects, func(object portable.Object) bool { return record.CustomPrefix+object.Key == strings.TrimSpace(kind) })
}

func stageKey(written *string) (pipeline, key string) {
	if written == nil {
		return "", ""
	}
	pipeline, stage, _ := strings.Cut(*written, ".")
	if pipeline == "" || stage == "" {
		return "", ""
	}
	return pipeline, workflow.StageKey(pipeline, stage)
}

func (c *checking) entry(ctx context.Context, written *packagePolicy, issues *portable.Issues) error {
	var problems fault.Problems
	entity, shaped, err := written.draft().shape(ctx, &problems)
	if err != nil {
		return err
	}
	for _, problem := range problems {
		if problem.Field != "record_type" || !c.packaged(written.RecordType) {
			issues.Add(problem.Field, "invalid_approval_policy", problem.Message)
		}
	}
	if shaped.Moment == approvals.StageChange {
		pipeline, key := stageKey(written.TargetStage)
		known := c.whole[key]
		if !c.pipelines[pipeline] {
			known = key != "" && c.keys.ID(crm.PipelineStage, key) != ""
		}
		if !known {
			issues.Add("target_stage", "unknown_stage", "must be `<pipeline key>.<stage key>` of a pipeline of the package or of the organization")
		}
	}
	if entity != nil && shaped.ConditionKind != "" {
		if err := c.fields(ctx, entity, shaped, written.Locked, issues); err != nil {
			return err
		}
	}
	for index := range written.Steps {
		one, path := &written.Steps[index], fmt.Sprintf("steps.%d.", index)
		switch approverKind(strings.TrimSpace(one.Approver)) {
		case oneUser:
			if c.keys.user(one.UserEmail) == nil {
				issues.Add(path+"user_email", "unknown_user", "must be the e-mail of a member of the organization")
			}
		case aRole:
			if c.keys.role(one.RoleKey) == nil {
				issues.Add(path+"role_key", "unknown_role", "must be the key of a role of the organization")
			}
		}
	}
	return nil
}

func (c *checking) fields(ctx context.Context, entity *record.Entity, shaped *policy, locked []string, issues *portable.Issues) error {
	found, err := shaped.conditionProblems(ctx, entity)
	if err != nil {
		return err
	}
	path := "condition_filter"
	if shaped.ConditionKind == byFormula {
		path = "condition_formula"
	}
	for _, problem := range found {
		issues.Add(path, "invalid_condition", problem.Field+": "+problem.Message)
	}
	lockable, err := lockableFields(ctx, entity)
	for index, field := range locked {
		if err == nil && !slices.Contains(lockable, strings.TrimSpace(field)) {
			issues.Add(fmt.Sprintf("locked_fields.%d", index), "unknown_field", "must be a field of the record type")
		}
	}
	return err
}

func plannedSteps(ctx context.Context, _ *configuration.Package, entries []packagePolicy, at time.Time) ([]portable.Step, error) {
	stored, err := policiesOf(ctx, "", nil)
	if err != nil {
		return nil, err
	}
	keys, err := loadKeys(ctx)
	if err != nil {
		return nil, err
	}
	next := 0
	for _, known := range stored {
		next = max(next, known.Position+1)
	}
	planned := make([]portable.Step, len(entries))
	for place := range entries {
		entry := &entries[place]
		item := configuration.NewItem(sectionKey, sectionItem, entry.Key, entry.Name)
		var current *policy
		if position := slices.IndexFunc(stored, func(known policy) bool { return known.Key == entry.Key }); position < 0 {
			item = item.Created(entry.snapshot().New())
		} else {
			current = &stored[position]
			before, err := keys.portable(current)
			if err != nil {
				return nil, err
			}
			item = item.Compared(configuration.Diff(before.snapshot(), entry.snapshot()))
		}
		id := clock.NewID()
		if current != nil {
			id = current.ID
		}
		planned[place] = portable.Step{Item: item, Resolves: reference, ID: id, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
			built, err := entry.resolve(ctx, keys, run)
			if err != nil || built == nil {
				return err
			}
			built.ID, built.UpdatedAt = id, clock.Moment{Time: at}
			if current != nil {
				built.Version, built.Position, built.CreatedBy, built.CreatedAt = current.Version+1, current.Position, current.CreatedBy, current.CreatedAt
				return built.update(ctx, tx)
			}
			scope, err := access.From(ctx)
			if err != nil {
				return err
			}
			built.Version, built.Position, built.CreatedBy, built.CreatedAt = 1, next, actingUser(scope), built.UpdatedAt
			next++
			return built.insert(ctx, tx)
		}}
	}
	return planned, nil
}

func (p *packagePolicy) resolve(ctx context.Context, keys *surroundingKeys, run *configuration.Run) (*policy, error) {
	var problems fault.Problems
	written := p.draft()
	_, built, err := written.shape(ctx, &problems)
	if err != nil || built.Moment == "" || built.ConditionKind == "" {
		return nil, err
	}
	if built.Moment == approvals.StageChange {
		_, key := stageKey(p.TargetStage)
		id := keys.Resolve(run, crm.PipelineStage, key)
		if id == "" {
			return nil, nil
		}
		built.TargetID = &id
	}
	built.Key, built.Name, built.Description, built.Active, built.DueHours, built.Locked = p.Key, strings.TrimSpace(p.Name), filled(p.Description), p.Active, written.dueHours, []string{}
	for _, field := range p.Locked {
		built.Locked = append(built.Locked, strings.TrimSpace(field))
	}
	for position, sent := range p.Steps {
		added := step{ID: clock.NewID(), Position: position, Name: filled(sent.Name), Kind: approverKind(strings.TrimSpace(sent.Approver)), Rule: anyone}
		if rule(strings.TrimSpace(sent.Rule)) == everyone {
			added.Rule = everyone
		}
		switch added.Kind {
		case oneUser:
			added.UserID = keys.user(sent.UserEmail)
		case aRole:
			added.RoleID = keys.role(sent.RoleKey)
		case ownerManager:
		default:
			continue
		}
		built.Steps = append(built.Steps, added)
	}
	if len(built.Steps) == 0 {
		return nil, nil
	}
	return built, nil
}

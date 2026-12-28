package sequences

import (
	"context"
	"slices"
	"strconv"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/email"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/worktime"
)

const (
	sectionKey         = "sequences"
	itemKind           = "sequence"
	templatesSection   = "email_templates"
	mostInPackage      = 100
	unresolvedTemplate = "00000000-0000-0000-0000-000000000000"
)

type packageStep struct {
	_           payload.Strict
	Kind        string  `json:"kind"`
	WaitDays    *uint32 `json:"wait_days,omitempty"`
	TemplateKey *string `json:"template_key,omitempty"`
	Subject     string  `json:"subject,default,omitempty"`
	HTML        *string `json:"body_html,omitempty"`
	Title       string  `json:"title,default,omitempty"`
}

type packageSequence struct {
	_           payload.Strict
	Key         string        `json:"key"`
	Name        string        `json:"name"`
	Description *string       `json:"description,omitempty"`
	Active      bool          `json:"is_active,default"`
	Opening     *string       `json:"window_start,omitempty"`
	Closing     *string       `json:"window_end,omitempty"`
	DailyLimit  *uint32       `json:"daily_limit,omitempty"`
	Steps       []packageStep `json:"steps,default"`
}

func (p *packageSequence) Defaults() { p.Active = true }

type planned struct {
	item     configuration.Item
	sequence *sequence
	created  bool
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 160 }

func (s *sequence) portable(keys map[string]string) *packageSequence {
	written := &packageSequence{
		Key: s.Key, Name: s.Name, Description: s.Description, Active: s.Active, Opening: new(worktime.ClockText(int(s.Opening))), Closing: new(worktime.ClockText(int(s.Closing))),
		DailyLimit: &s.DailyLimit, Steps: make([]packageStep, len(s.Steps)),
	}
	for index := range s.Steps {
		one := &s.Steps[index]
		shown := packageStep{Kind: string(one.Kind), Subject: one.Subject, HTML: one.HTML, Title: one.Title}
		if one.WaitDays > 0 {
			shown.WaitDays = &one.WaitDays
		}
		if one.TemplateID != nil {
			if key, known := keys[*one.TemplateID]; known {
				shown.TemplateKey = &key
			}
		}
		written.Steps[index] = shown
	}
	return written
}

func (s *sequence) properties(keys map[string]string) configuration.Snapshot {
	written := s.portable(keys)
	return configuration.Snapshot{
		{Name: "name", Value: written.Name}, {Name: "description", Value: written.Description}, {Name: "is_active", Value: written.Active},
		{Name: "window_start", Value: *written.Opening}, {Name: "window_end", Value: *written.Closing}, {Name: "daily_limit", Value: *written.DailyLimit},
		{Name: "steps", Value: written.Steps},
	}
}

func storedWithKeys(ctx context.Context) ([]sequence, map[string]string, error) {
	keys, err := templateKeys(ctx)
	if err != nil {
		return nil, nil, err
	}
	stored, err := everySequence(ctx)
	if err != nil {
		return nil, nil, err
	}
	for index := range stored {
		for _, one := range stored[index].Steps {
			if one.TemplateID != nil && keys[*one.TemplateID] == "" {
				return nil, nil, fault.New(fault.Unavailable, "email_template_catalog_unavailable", "a referenced email template is unavailable")
			}
		}
	}
	return stored, keys, nil
}

func (section) Export(ctx context.Context) (any, error) {
	stored, keys, err := storedWithKeys(ctx)
	if err != nil || len(stored) == 0 {
		return nil, err
	}
	written := make([]*packageSequence, len(stored))
	for index := range stored {
		written[index] = stored[index].portable(keys)
	}
	return written, nil
}

func (p *packageSequence) requests(templates map[string]string, planning bool) []stepRequest {
	requests := make([]stepRequest, len(p.Steps))
	for index := range p.Steps {
		one := &p.Steps[index]
		requests[index] = stepRequest{Kind: stepKind(one.Kind), WaitDays: one.WaitDays, Subject: &one.Subject, HTML: one.HTML, Title: &one.Title}
		if one.TemplateKey == nil {
			continue
		}
		id, known := templates[*one.TemplateKey]
		if !known && planning {
			id = unresolvedTemplate
		}
		requests[index].TemplateID = &id
	}
	return requests
}

func (p *packageSequence) build(current *sequence, templates map[string]string, planning bool, at time.Time, problems *fault.Problems) *sequence {
	known := make(map[string]string, len(templates)+1)
	for key, id := range templates {
		known[id] = key
	}
	if planning {
		known[unresolvedTemplate] = ""
	}
	built := newSequence("", at)
	built.CreatedBy, built.UpdatedBy = nil, nil
	if current != nil {
		built.ID, built.CreatedBy, built.CreatedAt = current.ID, current.CreatedBy, current.CreatedAt
	}
	built.Key, built.Active = p.Key, p.Active
	built.Name, _ = nameOf(p.Name, problems)
	if written := httpapi.Trimmed(p.Description); written != "" {
		built.Description = &written
	}
	built.openBetween(p.Opening, p.Closing, problems)
	if p.DailyLimit != nil {
		built.limitTo(*p.DailyLimit, problems)
	}
	var before []step
	if current != nil {
		before = current.Steps
	}
	built.Steps = checkSteps(p.requests(templates, planning), before, known, problems)
	for index := range built.Steps {
		if index < len(before) && before[index].Kind == built.Steps[index].Kind {
			built.Steps[index].ID = before[index].ID
		}
	}
	return built
}

func templatesOf(whole *configuration.Package) map[string]string {
	found := map[string]string{}
	written, _ := whole.Section(templatesSection).([]any)
	for _, entry := range written {
		content, _ := entry.(map[string]any)
		if key, named := content["key"].(string); named {
			found[key] = unresolvedTemplate
		}
	}
	return found
}

func (section) Validate(ctx context.Context, whole *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[[]packageSequence](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	var issues []configuration.Issue
	if len(written) > mostInPackage {
		issues = append(issues, configuration.Issue{Code: "too_many_sequences", Message: "a package can have at most 100 sequences"})
	}
	stored, err := templateKeys(ctx)
	if err != nil {
		return nil, err
	}
	templates := templatesOf(whole)
	for _, key := range stored {
		templates[key] = unresolvedTemplate
	}
	keys := map[string]bool{}
	for index := range written {
		at := strconv.Itoa(index)
		issues = append(issues, configuration.CheckKey(written[index].Key, at+".key", keys)...)
		for position, one := range written[index].Steps {
			if one.TemplateKey != nil && templates[*one.TemplateKey] == "" {
				issues = append(issues, configuration.Issue{
					Path: at + ".steps." + strconv.Itoa(position) + ".template_key", Code: "unknown_email_template",
					Message: "must be the key of an e-mail template of the organization or of the package",
				})
			}
		}
		var problems fault.Problems
		written[index].build(nil, templates, true, clock.Now(), &problems)
		for _, problem := range problems {
			issues = append(issues, configuration.Issue{Path: at + "." + problem.Field, Code: "invalid_sequence", Message: problem.Message})
		}
	}
	return issues, nil
}

func reconcile(ctx context.Context, content any, templates map[string]string, planning bool, at time.Time) ([]planned, error) {
	written, issue := configuration.ParseSection[[]packageSequence](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	stored, keys, err := storedWithKeys(ctx)
	if err != nil {
		return nil, err
	}
	if planning {
		templates = make(map[string]string, len(keys))
		for id, key := range keys {
			templates[key] = id
		}
	}
	plans := make([]planned, len(written))
	for index := range written {
		entry := &written[index]
		var current *sequence
		if place := slices.IndexFunc(stored, func(one sequence) bool { return one.Key == entry.Key }); place >= 0 {
			current = &stored[place]
		}
		var problems fault.Problems
		built := entry.build(current, templates, planning, at, &problems)
		if err := problems.Failure("invalid sequence " + entry.Key); err != nil {
			return nil, err
		}
		built.UpdatedBy = &scope.UserID
		item := configuration.NewItem(sectionKey, itemKind, entry.Key, entry.Name)
		if current == nil {
			built.CreatedBy = &scope.UserID
			item = item.Created(built.properties(keys).New())
		} else {
			item = item.Compared(configuration.Diff(current.properties(keys), built.properties(keys)))
		}
		plans[index] = planned{item, built, current == nil}
	}
	return plans, nil
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plans, err := reconcile(ctx, content, nil, true, time.Unix(0, 0))
	return configuration.ItemsOf(plans, func(plan *planned) configuration.Item { return plan.item }), err
}

func templatesIn(ctx context.Context, tx *database.Tx) (map[string]string, error) {
	reader, found, err := module.Provider[email.AutomationReader](ctx)
	if err != nil || !found {
		return nil, err
	}
	return reader.TemplateIDs(ctx, tx)
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	templates, err := templatesIn(ctx, tx)
	if err != nil {
		return err
	}
	plans, err := reconcile(ctx, run.Content, templates, false, run.Applied.At)
	if err != nil {
		return err
	}
	for index := range plans {
		plan := &plans[index]
		if plan.item.Action == configuration.Unchanged || !run.Decisions.Executes(&plan.item) {
			continue
		}
		write := updateSequence
		if plan.created {
			write = insertSequence
		}
		if err := write(ctx, tx, plan.sequence); err != nil {
			return err
		}
		run.Applied.Resolve(sequenceKind, plan.sequence.Key, plan.sequence.ID)
	}
	return nil
}

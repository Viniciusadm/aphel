package email

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/mailtext"
	"aphel/payload"
)

const (
	sectionKey     = "email_templates"
	itemKind       = "email_template"
	mostInAPackage = 200
)

type packageTemplate struct {
	_          payload.Strict
	Key        string  `json:"key"`
	Name       string  `json:"name"`
	RecordType *string `json:"record_type,omitempty"`
	Subject    string  `json:"subject,default"`
	HTML       string  `json:"body_html,default"`
}

type plannedTemplate struct {
	item     configuration.Item
	template *Template
	created  bool
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 150 }

func (section) Export(ctx context.Context) (any, error) {
	stored, err := templatesFor(ctx, ofOrganization, "", "")
	written := make([]packageTemplate, len(stored))
	for index := range stored {
		known := &stored[index]
		written[index] = packageTemplate{Key: known.Key, Name: known.Name, RecordType: known.RecordType, Subject: known.Subject, HTML: known.HTML}
	}
	return written, err
}

func (section) Validate(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[[]packageTemplate](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	var issues []configuration.Issue
	if len(written) > mostInAPackage {
		issues = append(issues, configuration.Issue{Code: "too_many_email_templates", Message: fmt.Sprintf("a package can have at most %d e-mail templates", mostInAPackage)})
	}
	keys := map[string]bool{}
	for index := range written {
		found, err := written[index].issues(ctx, strconv.Itoa(index)+".", keys)
		if err != nil {
			return nil, err
		}
		issues = append(issues, found...)
	}
	return issues, nil
}

func (p *packageTemplate) issues(ctx context.Context, at string, keys map[string]bool) ([]configuration.Issue, error) {
	issues := configuration.CheckKey(p.Key, at+"key", keys)
	if name := strings.TrimSpace(p.Name); name == "" || utf8.RuneCountInString(name) > longestTemplateName {
		issues = append(issues, configuration.Issue{Path: at + "name", Code: "invalid_name", Message: fmt.Sprintf("must have 1 to %d characters", longestTemplateName)})
	}
	if utf8.RuneCountInString(p.Subject) > longestSubject {
		issues = append(issues, configuration.Issue{Path: at + "subject", Code: "invalid_subject", Message: fmt.Sprintf("must have at most %d characters", longestSubject)})
	}
	if len(p.HTML) > longestTemplate {
		issues = append(issues, configuration.Issue{Path: at + "body_html", Code: "invalid_body", Message: fmt.Sprintf("must have at most %d bytes", longestTemplate)})
	}
	if kind := trimmed(p.RecordType); kind != "" {
		accepted, err := isEmailRecord(ctx, kind)
		if err != nil {
			return nil, err
		}
		if !accepted {
			issues = append(issues, configuration.Issue{Path: at + "record_type", Code: "invalid_record_type", Message: badRecordType})
		}
	}
	return issues, nil
}

func (t *Template) snapshot() configuration.Snapshot {
	return configuration.Snapshot{{Name: "name", Value: t.Name}, {Name: "record_type", Value: t.RecordType}, {Name: "subject", Value: t.Subject}, {Name: "body_html", Value: t.HTML}}
}

func (p *packageTemplate) onto(template Template, at time.Time) *Template {
	template.Name, template.RecordType = strings.Join(strings.Fields(p.Name), " "), optional(trimmed(p.RecordType))
	template.Subject, template.HTML = strings.TrimSpace(oneLine.Replace(p.Subject)), mailtext.Sanitize(p.HTML)
	template.UpdatedAt = clock.Moment{Time: at}
	return &template
}

func reconcile(ctx context.Context, content any, at time.Time) ([]plannedTemplate, error) {
	written, issue := configuration.ParseSection[[]packageTemplate](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	stored, err := templatesFor(ctx, ofOrganization, "", "")
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	plans := make([]plannedTemplate, len(written))
	for index := range written {
		entry, plan := &written[index], &plans[index]
		plan.item = configuration.NewItem(sectionKey, itemKind, entry.Key, entry.Name)
		place := slices.IndexFunc(stored, func(known Template) bool { return known.Key == entry.Key })
		if plan.created = place < 0; plan.created {
			plan.template = entry.onto(Template{ID: clock.NewID(), Key: entry.Key, Scope: ofOrganization, CreatedBy: &scope.UserID, CreatedAt: clock.Moment{Time: at}}, at)
			plan.item = plan.item.Created(plan.template.snapshot().New())
		} else {
			plan.template = entry.onto(stored[place], at)
			plan.item = plan.item.Compared(configuration.Diff(stored[place].snapshot(), plan.template.snapshot()))
		}
		plan.template.UpdatedBy = &scope.UserID
	}
	return plans, nil
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plans, err := reconcile(ctx, content, time.Unix(0, 0))
	return configuration.ItemsOf(plans, func(plan *plannedTemplate) configuration.Item { return plan.item }), err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	plans, err := reconcile(ctx, run.Content, run.Applied.At)
	if err != nil {
		return err
	}
	for index := range plans {
		plan := &plans[index]
		switch {
		case !run.Decisions.Executes(&plan.item):
		case plan.created:
			err = templates.Insert(ctx, tx, plan.template)
		default:
			err = templates.Update(ctx, tx, plan.template)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

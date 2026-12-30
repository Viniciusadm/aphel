package config_packages

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenant"
)

const (
	installRecord  = "config_package_install"
	packageApplied = "config_package.applied"
	exportedName   = "Configuração exportada"
)

type source struct {
	content  any
	template *string
}

func (s source) resolve(ctx context.Context) (any, error) {
	if s.template == nil {
		return s.content, nil
	}
	return findTemplate(ctx, *s.template)
}

func trimmedOptional(written *string) *string {
	text := httpapi.Trimmed(written)
	if text == "" {
		return nil
	}
	return &text
}

func exportPackage(ctx context.Context, request configuration.ExportRequest, locale string) (*configuration.Package, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	engine, err := newEngine(ctx)
	if err != nil {
		return nil, err
	}
	known, wanted := engine.keys(), map[string]bool{}
	selected := known
	if request.Sections != nil {
		selected = *request.Sections
	}
	refused := fault.Fields("invalid export")
	for _, key := range selected {
		wanted[key] = true
		if !slices.Contains(known, key) {
			refused.Fields = append(refused.Fields, fault.Violation{Field: "sections", Message: key + " is not a known section"})
		}
	}
	if len(refused.Fields) > 0 {
		return nil, refused
	}
	if request.Locale != nil {
		locale = *request.Locale
	}
	whole := configuration.New(configuration.Metadata{
		Name: cmp.Or(httpapi.Trimmed(request.Name), exportedName), Description: trimmedOptional(request.Description), Author: trimmedOptional(request.Author), Locale: locale,
	})
	for _, issue := range whole.HeaderIssues() {
		refused.Fields = append(refused.Fields, fault.Violation{Field: issue.Path, Message: issue.Message})
	}
	if len(refused.Fields) > 0 {
		return nil, refused
	}
	whole.Sections, err = engine.export(ctx, wanted)
	return whole, err
}

type inspected struct {
	engine  *engine
	whole   *configuration.Package
	issues  []configuration.Issue
	skipped []string
}

func inspectPackage(ctx context.Context, content any) (*inspected, error) {
	engine, err := newEngine(ctx)
	if err != nil {
		return nil, err
	}
	found := &inspected{engine: engine, skipped: []string{}}
	if found.whole, found.issues = configuration.ParseValue(content); len(found.issues) > 0 {
		return found, nil
	}
	if found.skipped, err = engine.prune(ctx, found.whole); err != nil {
		return nil, err
	}
	found.issues, err = engine.inspect(ctx, found.whole, false)
	return found, err
}

func planPackage(ctx context.Context, from source) (*configuration.Plan, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	content, err := from.resolve(ctx)
	if err != nil {
		return nil, err
	}
	found, err := inspectPackage(ctx, content)
	if err != nil {
		return nil, err
	}
	plan := &configuration.Plan{
		TemplateKey: from.template, Sections: []string{}, SkippedSections: []string{}, SkippedFields: found.skipped,
		Issues: append([]configuration.Issue{}, found.issues...), Items: []configuration.Item{},
	}
	if found.whole != nil {
		plan.Package = found.whole.Metadata()
	}
	if len(found.issues) > 0 {
		return plan, nil
	}
	plan.Valid = true
	plan.Sections, plan.SkippedSections = found.engine.sections(found.whole, true), found.engine.sections(found.whole, false)
	if plan.Items, err = found.engine.plan(ctx, found.whole); err != nil {
		return nil, err
	}
	plan.Summary = configuration.Summarize(plan.Items)
	plan.Fingerprint, err = digest(plan.Items)
	return plan, err
}

func checkDecisions(items []configuration.Item, decisions configuration.Decisions) error {
	problems := map[string]string{}
	for id, decision := range decisions {
		path := "decisions." + id
		place := slices.IndexFunc(items, func(item configuration.Item) bool { return item.ID == id })
		switch {
		case place < 0:
			problems[path] = "is not an item of the plan"
		case items[place].Action != configuration.SkipConflict:
			problems[path] = "is not a conflict"
		case decision == configuration.ApplyConflict && !items[place].Resolvable():
			problems[path] = "this conflict cannot be applied, only skipped"
		}
	}
	return refusedChoices("invalid_decision", "invalid conflict decisions", problems)
}

func applyPackage(ctx context.Context, from source, fingerprint string, decisions configuration.Decisions) (*configuration.Result, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	content, err := from.resolve(ctx)
	if err != nil {
		return nil, err
	}
	found, err := inspectPackage(ctx, content)
	if err != nil {
		return nil, err
	}
	if len(found.issues) > 0 {
		return nil, refusedPackage(found.issues)
	}
	items, err := found.engine.plan(ctx, found.whole)
	if err != nil {
		return nil, err
	}
	current, err := digest(items)
	if err != nil {
		return nil, err
	}
	if current != fingerprint {
		return nil, outdated("the organization changed since the plan was made; review the plan again")
	}
	if err := checkDecisions(items, decisions); err != nil {
		return nil, err
	}
	result := &configuration.Result{}
	result.Applied, result.Summary = decisions.Outcome(items)
	summary := summaryOf(result.Summary, found.engine.sections(found.whole, true))
	summary["no_op"] = len(result.Applied) == 0
	if result.Install, err = newInstall(ctx, found.whole, from.template, content, summary); err != nil {
		return nil, err
	}
	changes := make([]change.Field, len(result.Applied))
	for index, item := range result.Applied {
		changes[index] = change.Field{Field: item.ID, New: string(item.Action)}
	}
	return result, found.engine.execute(ctx, found.whole, decisions, result.Install, func(ctx context.Context, tx *database.Tx) error {
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: installRecord, ID: result.Install.ID}, Type: packageApplied, Changes: changes,
			Payload: map[string]any{"install_id": result.Install.ID, "name": result.Install.Name, "template_key": from.template, "summary": summary},
		})
	})
}

func summaryOf(counted configuration.Summary, sections []string) map[string]any {
	return map[string]any{
		"create": counted.Create, "update": counted.Update, "skip_conflict": counted.SkipConflict, "unchanged": counted.Unchanged, "sections": sections,
	}
}

func newInstall(ctx context.Context, whole *configuration.Package, template *string, content any, summary map[string]any) (*configuration.Install, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	written, err := database.JSON(content)
	return &configuration.Install{
		ID: clock.NewID(), Name: whole.Name, FormatVersion: int(whole.FormatVersion), TemplateKey: template,
		Package: []byte(written), Summary: summary, InstalledBy: &scope.UserID, InstalledAt: clock.Now(),
	}, err
}

func (e *engine) execute(ctx context.Context, whole *configuration.Package, decisions configuration.Decisions, install *configuration.Install,
	finish func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		applied := configuration.NewApplied(install.InstalledAt)
		err := e.each(whole, func(section configuration.Section, content any) error {
			return section.Apply(ctx, tx, &configuration.Run{Package: whole, Content: content, Decisions: decisions, Applied: applied})
		})
		if err != nil {
			return err
		}
		if err := insertInstall(ctx, tx, install); err != nil {
			return err
		}
		return finish(ctx, tx)
	})
}

func configure(ctx context.Context, template string) error {
	from := source{template: &template}
	plan, err := planPackage(ctx, from)
	if err != nil {
		return err
	}
	if !plan.Valid {
		var problems []string
		for _, issue := range plan.Issues[:min(len(plan.Issues), 5)] {
			problems = append(problems, issue.Path+": "+issue.Message)
		}
		return fault.Newf(fault.Configuration, "", "blueprint template %s is not valid (%s)", template, strings.Join(problems, "; "))
	}
	_, err = applyPackage(ctx, from, plan.Fingerprint, nil)
	return err
}

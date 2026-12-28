package knowledge

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/configuration"
	"aphel/contracts/publication"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	sectionKey     = "knowledge_articles"
	articleItem    = "knowledge_article"
	teamReference  = "teams.team"
	publishReason  = "config_package"
	mostArticles   = 500
	longestTitle   = 200
	longestSummary = 600
	longestBody    = 65535
	sectionPage    = 200
)

type packageArticle struct {
	_         payload.Strict
	Key       string  `json:"key"`
	Title     string  `json:"title"`
	Summary   *string `json:"summary,omitempty"`
	Body      string  `json:"body"`
	Team      *string `json:"team,omitempty"`
	Published bool    `json:"published,default"`
}

type stored struct {
	id        string
	title     string
	summary   *string
	body      string
	team      string
	published bool
}

type plannedArticle struct {
	item  configuration.Item
	id    string
	entry packageArticle
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 70 }

func filled(value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}

func storedArticles(ctx context.Context) (found []stored, err error) {
	err = each(ctx, nil, sectionPage, func(page []record.Values) bool {
		for _, values := range page {
			summary := written(values, draft+"summary")
			title, ok := values[draft+"title"].(string)
			if !ok {
				title = written(values, "title")
			}
			found = append(found, stored{
				id: written(values, "id"), title: title, summary: filled(&summary), body: written(values, draft+"body"),
				team: written(values, "team_id"), published: values[stateField] == publication.Published,
			})
		}
		return true
	})
	slices.SortFunc(found, func(left, right stored) int { return cmp.Compare(left.id, right.id) })
	return found, err
}

func keyedArticles(ctx context.Context) ([]stored, []configuration.Keyed, error) {
	found, err := storedArticles(ctx)
	if err != nil {
		return nil, nil, err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	known, err := keys.Keys(ctx, article)
	if err != nil {
		return nil, nil, err
	}
	named := make([]configuration.Named, len(found))
	for index := range found {
		named[index] = configuration.Named{ID: found[index].id, Name: found[index].title}
	}
	return found, configuration.AssignKeys(named, known), nil
}

func (section) Export(ctx context.Context) (any, error) {
	found, keyed, err := keyedArticles(ctx)
	if err != nil {
		return nil, err
	}
	teams, err := configuration.ReferenceKeys(ctx, teamReference)
	exported := make([]packageArticle, len(found))
	for index, known := range found {
		exported[index] = packageArticle{Key: keyed[index].Key, Title: known.title, Summary: known.summary, Body: known.body, Published: known.published}
		if key, ok := teams[known.team]; ok {
			exported[index].Team = &key
		}
	}
	return exported, err
}

func (section) Validate(ctx context.Context, whole *configuration.Package, content any) ([]configuration.Issue, error) {
	entries, issue := configuration.ParseSection[[]packageArticle](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	var issues []configuration.Issue
	if len(entries) > mostArticles {
		issues = append(issues, configuration.Issue{Code: "too_many_articles", Message: "a package can have at most 500 articles"})
	}
	teams, err := configuration.PackageReferenceKeys(ctx, whole, teamReference)
	if err != nil {
		return nil, err
	}
	current, err := configuration.ReferenceKeys(ctx, teamReference)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for key := range teams {
		known[key] = true
	}
	for _, key := range current {
		known[key] = true
	}
	keys := map[string]bool{}
	for index := range entries {
		at := strconv.Itoa(index)
		issues = append(issues, configuration.CheckKey(entries[index].Key, at+".key", keys)...)
		issues = append(issues, configuration.Under(at, entries[index].issues(known))...)
	}
	return issues, nil
}

func (a *packageArticle) issues(teams map[string]bool) (issues []configuration.Issue) {
	refuse := func(refused bool, path, code, message string) {
		if refused {
			issues = append(issues, configuration.Issue{Path: path, Code: code, Message: message})
		}
	}
	title, summary, team := utf8.RuneCountInString(strings.TrimSpace(a.Title)), filled(a.Summary), filled(a.Team)
	refuse(title == 0 || title > longestTitle, "title", "invalid_title", "must have between 1 and 200 characters")
	refuse(summary != nil && utf8.RuneCountInString(*summary) > longestSummary, "summary", "too_long", "must have at most 600 characters")
	refuse(utf8.RuneCountInString(a.Body) > longestBody, "body", "too_long", "must have at most 65535 characters")
	refuse(a.Published && strings.TrimSpace(a.Body) == "", "body", "empty_body", "a published article needs content")
	refuse(team != nil && !teams[*team], "team", "unknown_team", "must be the key of a team in the package or in the organization")
	return issues
}

func snapshot(title string, summary *string, body string, team *string, published bool) configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "title", Value: title}, {Name: "summary", Value: summary}, {Name: "body", Value: body}, {Name: "team", Value: team}, {Name: "published", Value: published},
	}
}

func (a *packageArticle) snapshot(published bool) configuration.Snapshot {
	return snapshot(strings.TrimSpace(a.Title), filled(a.Summary), a.Body, filled(a.Team), published)
}

func reconcile(ctx context.Context, content any) ([]plannedArticle, error) {
	entries, issue := configuration.ParseSection[[]packageArticle](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	found, keyed, err := keyedArticles(ctx)
	if err != nil {
		return nil, err
	}
	teams, err := configuration.ReferenceKeys(ctx, teamReference)
	if err != nil {
		return nil, err
	}
	plans := make([]plannedArticle, len(entries))
	for index, entry := range entries {
		item := configuration.NewItem(sectionKey, articleItem, entry.Key, strings.TrimSpace(entry.Title))
		position := slices.IndexFunc(keyed, func(known configuration.Keyed) bool { return known.Key == entry.Key })
		if position < 0 {
			plans[index] = plannedArticle{item.Created(entry.snapshot(entry.Published).New()), "", entry}
			continue
		}
		current := found[position]
		var team *string
		if current.team != "" {
			key := cmp.Or(teams[current.team], current.team)
			team = &key
		}
		before := snapshot(current.title, current.summary, current.body, team, current.published)
		plans[index] = plannedArticle{item.Compared(configuration.Diff(before, entry.snapshot(entry.Published || current.published))), current.id, entry}
	}
	return plans, nil
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plans, err := reconcile(ctx, content)
	items := make([]configuration.Item, len(plans))
	for index := range plans {
		items[index] = plans[index].item
	}
	return items, err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	publisher, enabled, err := module.Provider[publication.Publisher](ctx)
	if err != nil {
		return err
	}
	if !enabled {
		return fault.New(fault.Configuration, "", "the publication module is not enabled")
	}
	teams, err := configuration.ReferenceKeys(ctx, teamReference)
	if err != nil {
		return err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return err
	}
	plans, err := reconcile(ctx, run.Content)
	if err != nil {
		return err
	}
	for index := range plans {
		plan := &plans[index]
		executes := run.Decisions.Executes(&plan.item)
		if !executes && (plan.item.Action != configuration.Unchanged || plan.id == "") {
			continue
		}
		if executes {
			if err := plan.save(ctx, tx, run, teams); err != nil {
				return err
			}
			if plan.entry.Published {
				if err := publisher.Publish(ctx, tx, change.Ref{Type: article, ID: plan.id}, publishReason); err != nil {
					return err
				}
			}
		}
		if err := keys.Assign(ctx, tx, article, plan.id, plan.entry.Key); err != nil {
			return err
		}
		run.Applied.Resolve(article, plan.entry.Key, plan.id)
	}
	return nil
}

func (p *plannedArticle) save(ctx context.Context, tx *database.Tx, run *configuration.Run, teams map[string]string) error {
	values := record.Values{draft + "title": strings.TrimSpace(p.entry.Title), draft + "summary": nil, draft + "body": p.entry.Body, "team_id": nil}
	if summary := filled(p.entry.Summary); summary != nil {
		values[draft+"summary"] = *summary
	}
	if key := filled(p.entry.Team); key != nil {
		team := run.Applied.Resolved(teamReference, *key)
		for id, known := range teams {
			if team == "" && known == *key {
				team = id
			}
		}
		if team == "" {
			return fault.Newf(fault.Validation, "", "the article %s references the team %s, which was not applied", p.entry.Key, *key)
		}
		values["team_id"] = team
	}
	known, err := entityIn(ctx)
	if err != nil {
		return err
	}
	if p.id != "" {
		return records.UpdateIn(ctx, tx, known, p.id, values)
	}
	input, err := records.InputFrom(values)
	if err != nil {
		return err
	}
	write, err := records.CreateIn(ctx, tx, known, input)
	if err == nil {
		p.id = write.Record.ID
	}
	return err
}

func referenceKeys(ctx context.Context) (map[string]string, error) {
	_, keyed, err := keyedArticles(access.With(ctx, access.System()))
	keys := make(map[string]string, len(keyed))
	for _, known := range keyed {
		keys[known.ID] = known.Key
	}
	return keys, err
}

func packageKeys(whole *configuration.Package) []string {
	entries, _ := configuration.ParseSection[[]packageArticle](whole.Section(sectionKey))
	keys := make([]string, len(entries))
	for index, entry := range entries {
		keys[index] = entry.Key
	}
	return keys
}

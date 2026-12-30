package service_catalog

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/services"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/portable"
	"aphel/record"
)

const (
	sectionKey  = "services"
	sectionItem = "service"
	teamKind    = "teams.team"

	mostServices = 500
	longestName  = 160
	longestText  = 20_000
	mostLines    = 50
	longestLine  = 300
)

var (
	executions = []string{services.Manual, services.Assisted, services.Autonomous}
	audiences  = []string{services.ForCustomers, services.ForStaff, services.ForBoth}
)

type packageService struct {
	_            payload.Strict
	Key          string   `json:"key"`
	Name         string   `json:"name"`
	Description  *string  `json:"description,omitempty"`
	Team         *string  `json:"team,omitempty"`
	Priority     string   `json:"default_priority,default"`
	Execution    string   `json:"execution_mode,default"`
	Required     []string `json:"required_info,default,omitempty"`
	Tasks        []string `json:"tasks,default,omitempty"`
	Instructions *string  `json:"ai_instructions,omitempty"`
	Requestable  bool     `json:"customer_requestable,default,omitempty"`
	Audience     *string  `json:"audience,omitempty"`
}

func (p *packageService) Defaults() { p.Priority, p.Execution = record.Normal, services.Manual }

var section = &portable.Section[[]packageService]{Name: sectionKey, Place: 20, Read: export, Check: check, Steps: steps}

func filled(value *string) *string {
	written := strings.TrimSpace(textOf(value))
	if written == "" {
		return nil
	}
	return &written
}

func (p *packageService) audience() string {
	if p.Audience == nil {
		return services.ForCustomers
	}
	return strings.TrimSpace(*p.Audience)
}

func (p *packageService) onto(service services.Service) *services.Service {
	service.Name, service.Description, service.Instructions = strings.TrimSpace(p.Name), filled(p.Description), filled(p.Instructions)
	service.Priority, service.Execution, service.Audience = strings.TrimSpace(p.Priority), strings.TrimSpace(p.Execution), p.audience()
	service.Required, service.Tasks, service.Requestable, service.Archived = linesOf(p.Required...), linesOf(p.Tasks...), p.Requestable, false
	return &service
}

func snapshot(service *services.Service, team *string) configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: service.Name}, {Name: "description", Value: service.Description}, {Name: "team", Value: team},
		{Name: "default_priority", Value: service.Priority}, {Name: "execution_mode", Value: service.Execution},
		{Name: "required_info", Value: service.Required}, {Name: "tasks", Value: service.Tasks}, {Name: "ai_instructions", Value: service.Instructions},
		{Name: "customer_requestable", Value: service.Requestable}, {Name: "audience", Value: service.Audience}, {Name: "archived", Value: service.Archived},
	}
}

func keyed(ctx context.Context) ([]services.Service, []configuration.Keyed, error) {
	stored, err := listed(ctx, "ORDER BY created_at, id")
	if err != nil {
		return nil, nil, err
	}
	keys, err := portable.Keyed(ctx, services.Type, stored, func(known *services.Service) configuration.Named {
		return configuration.Named{ID: known.ID, Name: known.Name}
	})
	return stored, keys, err
}

func export(ctx context.Context) (any, error) {
	teams, err := configuration.LoadIndex(ctx, teamKind)
	if err != nil {
		return nil, err
	}
	stored, keys, err := keyed(ctx)
	exported := []packageService{}
	for index, service := range stored {
		if service.Archived {
			continue
		}
		written := packageService{
			Key: keys[index].Key, Name: service.Name, Description: service.Description, Priority: service.Priority, Execution: service.Execution,
			Required: service.Required, Tasks: service.Tasks, Instructions: service.Instructions, Requestable: service.Requestable,
		}
		if key := teams.Key(teamKind, textOf(service.TeamID)); key != "" {
			written.Team = &key
		}
		if service.Audience != services.ForCustomers {
			written.Audience = &service.Audience
		}
		exported = append(exported, written)
	}
	return exported, err
}

func check(ctx context.Context, whole *configuration.Package, entries []packageService, issues *portable.Issues) error {
	if len(entries) > mostServices {
		issues.Add("", "too_many_services", fmt.Sprintf("a package can have at most %d services", mostServices))
	}
	index, err := configuration.LoadIndex(ctx, teamKind)
	if err != nil {
		return err
	}
	known, err := index.With(ctx, whole)
	if err != nil {
		return err
	}
	keys, names := map[string]bool{}, map[string]bool{}
	for place := range entries {
		entry, at := &entries[place], strconv.Itoa(place)
		issues.Key(entry.Key, at+".key", keys)
		issues.Name(entry.Name, at+".name", longestName, names)
		*issues = append(*issues, configuration.Under(at, entry.issues(known))...)
	}
	return nil
}

func (p *packageService) issues(known *configuration.KnownKeys) []configuration.Issue {
	var issues portable.Issues
	for _, written := range []struct {
		path  string
		value *string
	}{{"description", p.Description}, {"ai_instructions", p.Instructions}} {
		if utf8.RuneCountInString(strings.TrimSpace(textOf(written.value))) > longestText {
			issues.Add(written.path, "too_long", fmt.Sprintf("must have at most %d characters", longestText))
		}
	}
	if team := filled(p.Team); team != nil && !known.Holds(teamKind, *team) {
		issues.Add("team", "unknown_team", "must be the key of a team in the package or in the organization")
	}
	for _, choice := range []struct {
		path, code, value string
		known             []string
	}{
		{"default_priority", "invalid_priority", p.Priority, record.Priorities}, {"execution_mode", "invalid_execution_mode", p.Execution, executions},
		{"audience", "invalid_audience", p.audience(), audiences},
	} {
		if !slices.Contains(choice.known, strings.TrimSpace(choice.value)) {
			issues.Add(choice.path, choice.code, "must be one of "+strings.Join(choice.known, ", "))
		}
	}
	for _, list := range []struct {
		path, code, items string
		lines             []string
	}{{"tasks", "invalid_tasks", "tasks", linesOf(p.Tasks...)}, {"required_info", "invalid_required_info", "items", linesOf(p.Required...)}} {
		if len(list.lines) > mostLines || slices.ContainsFunc(list.lines, func(line string) bool { return utf8.RuneCountInString(line) > longestLine }) {
			issues.Add(list.path, list.code, fmt.Sprintf("at most %d %s of up to %d characters", mostLines, list.items, longestLine))
		}
	}
	return issues
}

func steps(ctx context.Context, _ *configuration.Package, entries []packageService, at time.Time) ([]portable.Step, error) {
	stored, keys, err := keyed(ctx)
	if err != nil {
		return nil, err
	}
	index, err := configuration.LoadIndex(ctx, teamKind)
	if err != nil {
		return nil, err
	}
	planned := make([]portable.Step, len(entries))
	for place := range entries {
		entry := &entries[place]
		team := filled(entry.Team)
		item := configuration.NewItem(sectionKey, sectionItem, entry.Key, strings.TrimSpace(entry.Name))
		position := slices.IndexFunc(keys, func(known configuration.Keyed) bool { return known.Key == entry.Key })
		var proposed *services.Service
		if position < 0 {
			proposed = entry.onto(services.Service{ID: clock.NewID()})
			item = item.Created(snapshot(proposed, team).New())
		} else {
			current := &stored[position]
			proposed = entry.onto(*current)
			var currentTeam *string
			if current.TeamID != nil {
				key := index.KeyOr(teamKind, *current.TeamID)
				currentTeam = &key
			}
			item = item.Compared(configuration.Diff(snapshot(current, currentTeam), snapshot(proposed, team)))
		}
		planned[place] = portable.Step{Item: item, Reference: services.Type, ID: proposed.ID, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
			if proposed.TeamID = nil; team != nil {
				id := index.Resolve(run, teamKind, *team)
				if id == "" {
					return fault.Newf(fault.Validation, "", "the service %s references the team %s, which was not applied", entry.Key, *team)
				}
				proposed.TeamID = &id
			}
			return save(ctx, tx, proposed, position < 0, at)
		}}
	}
	return planned, nil
}

var references = portable.References(services.Type, sectionKey, func(entry *packageService) string { return entry.Key }, keyed)

package business_calendar

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/text"
	"aphel/worktime"
)

const (
	sectionKey    = "business_calendars"
	calendarKind  = "business_calendar"
	teamReference = "teams.team"
)

type packageCalendar struct {
	_           payload.Strict
	Key         string                      `json:"key"`
	Name        string                      `json:"name"`
	Timezone    string                      `json:"timezone"`
	WeeklyHours []worktime.WeeklyHoursEntry `json:"weekly_hours"`
	Closures    []closureInput              `json:"closures,default,omitempty"`
	Teams       []string                    `json:"teams,default,omitempty"`
	Default     bool                        `json:"default,default"`
}

type planned struct {
	item     configuration.Item
	calendar *businessCalendar
	teams    []string
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 10 }

func keyed(ctx context.Context) ([]businessCalendar, []configuration.Keyed, error) {
	stored, err := findCalendars(ctx, byAge)
	if err != nil {
		return nil, nil, err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	known, err := keys.Keys(ctx, reference)
	if err != nil {
		return nil, nil, err
	}
	named := make([]configuration.Named, len(stored))
	for index := range stored {
		named[index] = configuration.Named{ID: stored[index].ID, Name: stored[index].Name}
	}
	return stored, configuration.AssignKeys(named, known), nil
}

func tidyKeys(written []string) []string {
	keys := make([]string, len(written))
	for index, key := range written {
		keys[index] = strings.TrimSpace(key)
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

func (section) Export(ctx context.Context) (any, error) {
	stored, keys, err := keyed(ctx)
	if err != nil {
		return nil, err
	}
	teams, err := configuration.ReferenceKeys(ctx, teamReference)
	written := make([]packageCalendar, len(stored))
	for index := range stored {
		known := &stored[index]
		entry := packageCalendar{Key: keys[index].Key, Name: known.Name, Timezone: known.Timezone, WeeklyHours: known.WeeklyHours, Default: known.IsDefault}
		for _, day := range known.Closures {
			entry.Closures = append(entry.Closures, closureInput{Date: day.Date, Name: day.Name, Yearly: day.Yearly})
		}
		for _, id := range known.TeamIDs {
			if key, found := teams[id]; found {
				entry.Teams = append(entry.Teams, key)
			}
		}
		entry.Teams = tidyKeys(entry.Teams)
		written[index] = entry
	}
	return written, err
}

type inspection struct {
	issues   []configuration.Issue
	keys     map[string]bool
	names    map[string]bool
	assigned map[string]bool
	teams    map[string]bool
}

func (i *inspection) refuse(path, code, message string) {
	i.issues = append(i.issues, configuration.Issue{Path: path, Code: code, Message: message})
}

func (section) Validate(ctx context.Context, whole *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[[]packageCalendar](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	stored, keys, err := keyed(ctx)
	if err != nil {
		return nil, err
	}
	teams, err := configuration.PackageReferenceKeys(ctx, whole, teamReference)
	if err != nil {
		return nil, err
	}
	existing, err := configuration.ReferenceKeys(ctx, teamReference)
	if err != nil {
		return nil, err
	}
	found := &inspection{keys: map[string]bool{}, names: map[string]bool{}, assigned: map[string]bool{}, teams: map[string]bool{}}
	for key := range teams {
		found.teams[key] = true
	}
	for _, key := range existing {
		found.teams[key] = true
	}
	total, defaults := len(stored), 0
	for _, entry := range written {
		if positionOf(keys, entry.Key) < 0 {
			total++
		}
		if entry.Default {
			defaults++
		}
	}
	if total > mostCalendars {
		found.refuse("", codeTooMany, tooMany())
	}
	if defaults > 1 {
		found.refuse("", "multiple_default_calendars", "only one business calendar can be the default")
	}
	for index := range written {
		found.check(index, &written[index])
	}
	return found.issues, nil
}

func positionOf(keys []configuration.Keyed, key string) int {
	return slices.IndexFunc(keys, func(known configuration.Keyed) bool { return known.Key == key })
}

func (i *inspection) check(index int, entry *packageCalendar) {
	at := fmt.Sprintf("%d.", index)
	i.issues = append(i.issues, configuration.CheckKey(entry.Key, at+"key", i.keys)...)
	name, problem := tidyName(entry.Name)
	switch folded := text.Fold(name); {
	case problem != "":
		i.refuse(at+"name", "invalid_name", problem)
	case i.names[folded]:
		i.refuse(at+"name", "duplicated_name", "is declared more than once")
	default:
		i.names[folded] = true
	}
	if _, known := clock.Zone(entry.Timezone); !known {
		i.refuse(at+"timezone", "invalid_timezone", invalidZone)
	}
	var problems fault.Problems
	worktime.Check("weekly_hours", entry.WeeklyHours, &problems)
	checkClosures(entry.Closures, &problems)
	for _, violation := range problems {
		i.refuse(at+violation.Field, "invalid_value", violation.Message)
	}
	for place, written := range entry.Teams {
		team, path := strings.TrimSpace(written), fmt.Sprintf("%steams.%d", at, place)
		switch {
		case !i.teams[team]:
			i.refuse(path, "unknown_team", "must be the key of a team in the package or in the organization")
		case i.assigned[team]:
			i.refuse(path, "team_in_several_calendars", "a team can follow only one business calendar")
		default:
			i.assigned[team] = true
		}
	}
}

func (c *businessCalendar) snapshot(teams []string) configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "name", Value: c.Name}, {Name: "timezone", Value: c.Timezone}, {Name: "weekly_hours", Value: c.WeeklyHours},
		{Name: "closures", Value: c.Closures}, {Name: "teams", Value: teams}, {Name: "default", Value: c.IsDefault},
	}
}

func (p *packageCalendar) onto(calendar businessCalendar, at time.Time) *businessCalendar {
	var ignored fault.Problems
	calendar.Name = strings.TrimSpace(p.Name)
	if name, problem := tidyName(p.Name); problem == "" {
		calendar.Name = name
	}
	if zone, known := clock.Zone(p.Timezone); known {
		calendar.Timezone = zone.String()
	}
	calendar.WeeklyHours = worktime.Entries(worktime.Check("weekly_hours", p.WeeklyHours, &ignored))
	calendar.Closures = checkClosures(p.Closures, &ignored)
	calendar.IsDefault = calendar.IsDefault || p.Default
	calendar.UpdatedAt.Time = at
	return &calendar
}

func reconcile(ctx context.Context, content any, at time.Time) ([]planned, error) {
	written, issue := configuration.ParseSection[[]packageCalendar](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	stored, keys, err := keyed(ctx)
	if err != nil {
		return nil, err
	}
	teamKeys, err := configuration.ReferenceKeys(ctx, teamReference)
	if err != nil {
		return nil, err
	}
	hasDefault := slices.ContainsFunc(stored, func(known businessCalendar) bool { return known.IsDefault })
	plans := make([]planned, len(written))
	for index := range written {
		entry := &written[index]
		plan := planned{teams: tidyKeys(entry.Teams)}
		position := positionOf(keys, entry.Key)
		var changes []configuration.Change
		if position < 0 {
			blank := businessCalendar{ID: clock.NewID(), CreatedAt: clock.Instant{Time: at}, settings: settings{Timezone: "UTC", IsDefault: !hasDefault}}
			plan.calendar = entry.onto(blank, at)
			hasDefault = hasDefault || plan.calendar.IsDefault
			changes = plan.calendar.snapshot(plan.teams).New()
		} else {
			current := &stored[position]
			plan.calendar = entry.onto(*current, at)
			changes = configuration.Diff(current.snapshot(keysOfTeams(current.TeamIDs, teamKeys)), plan.calendar.snapshot(plan.teams))
		}
		name := plan.calendar.Name
		plan.item = configuration.NewItem(sectionKey, calendarKind, entry.Key, name)
		taken := false
		for place, known := range keys {
			taken = taken || known.Key != entry.Key && text.Fold(stored[place].Name) == text.Fold(name)
		}
		switch {
		case taken && (position < 0 || stored[position].Name != name):
			plan.item = plan.item.Conflicting(changes, codeNameTaken, "the organization already has another business calendar named "+name, false)
		case position < 0:
			plan.item = plan.item.Created(changes)
		default:
			plan.item = plan.item.Compared(changes)
		}
		plans[index] = plan
	}
	return plans, nil
}

func keysOfTeams(ids []string, known map[string]string) []string {
	keys := make([]string, len(ids))
	for index, id := range ids {
		keys[index] = id
		if key, found := known[id]; found {
			keys[index] = key
		}
	}
	return tidyKeys(keys)
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plans, err := reconcile(ctx, content, time.Unix(0, 0))
	return configuration.ItemsOf(plans, func(plan *planned) configuration.Item { return plan.item }), err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	teamKeys, err := configuration.ReferenceKeys(ctx, teamReference)
	if err != nil {
		return err
	}
	stored := map[string]string{}
	for id, key := range teamKeys {
		stored[key] = id
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return err
	}
	plans, err := reconcile(ctx, run.Content, run.Applied.At)
	if err != nil {
		return err
	}
	for index := range plans {
		plan := &plans[index]
		executes := run.Decisions.Executes(&plan.item)
		if !executes && plan.item.Action != configuration.Unchanged {
			continue
		}
		if executes {
			if plan.calendar.TeamIDs, err = resolveTeams(run.Applied, stored, plan.teams); err != nil {
				return err
			}
			if err := saveCalendar(ctx, tx, plan.calendar); err != nil {
				return err
			}
		}
		if err := keys.Assign(ctx, tx, reference, plan.calendar.ID, plan.item.Key); err != nil {
			return err
		}
		run.Applied.Resolve(reference, plan.item.Key, plan.calendar.ID)
	}
	return nil
}

func resolveTeams(applied *configuration.Applied, stored map[string]string, keys []string) ([]string, error) {
	ids := make([]string, len(keys))
	for index, key := range keys {
		if ids[index] = applied.Resolved(teamReference, key); ids[index] == "" {
			ids[index] = stored[key]
		}
		if ids[index] == "" {
			return nil, fault.New(fault.Validation, "", "the business calendar references the team "+key+", which was not applied")
		}
	}
	return ids, nil
}

func referenceKeys(ctx context.Context) (map[string]string, error) {
	_, known, err := keyed(ctx)
	keys := make(map[string]string, len(known))
	for _, entry := range known {
		keys[entry.ID] = entry.Key
	}
	return keys, err
}

func packageKeys(whole *configuration.Package) []string {
	written, _ := configuration.ParseSection[[]packageCalendar](whole.Sections[sectionKey])
	keys := make([]string, len(written))
	for index := range written {
		keys[index] = written[index].Key
	}
	return keys
}

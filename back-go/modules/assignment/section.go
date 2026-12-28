package assignment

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
	contract "aphel/contracts/assignment"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/module"
	"aphel/payload"
	"aphel/portable"
)

const (
	sectionKey       = "assignment_rules"
	mostPackageRules = 100
)

type packageMember struct {
	_      payload.Strict
	Email  string `json:"email"`
	Weight uint32 `json:"weight,default"`
}

func (m *packageMember) Defaults() { m.Weight = leastWeight }

type packageRoute struct {
	_      payload.Strict
	Values []string `json:"values"`
	Team   *string  `json:"team,omitempty"`
	Users  []string `json:"users,omitempty,default"`
	Queue  bool     `json:"queue,omitempty,default"`
}

type packageRouting struct {
	_        payload.Strict
	Field    string         `json:"field"`
	Routes   []packageRoute `json:"routes"`
	Fallback string         `json:"fallback,default"`
}

func (r *packageRouting) Defaults() { r.Fallback = string(toMembers) }

type packageRule struct {
	_           payload.Strict
	Key         string          `json:"key"`
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	RecordType  string          `json:"record_type"`
	Strategy    string          `json:"strategy"`
	Active      bool            `json:"is_active,default"`
	Members     []packageMember `json:"members,omitempty,default"`
	Routing     *packageRouting `json:"routing,omitempty"`
}

func (r *packageRule) Defaults() { r.Active = true }

var section = &portable.Section[[]packageRule]{Name: sectionKey, Place: 135, Read: exported, Check: checkPackage, Steps: steps}

type directory struct {
	userByEmail, emailByUser map[string]string
	teamByName, nameByTeam   map[string]string
}

func (d *directory) email(user string) string {
	if email, known := d.emailByUser[user]; known {
		return email
	}
	return user
}

func (d *directory) team(id *string) *string {
	if id == nil {
		return nil
	}
	if name, known := d.nameByTeam[*id]; known {
		return &name
	}
	return id
}

func folded(written string) string { return strings.ToLower(strings.TrimSpace(written)) }

func exported(ctx context.Context) (any, error) {
	rules, err := allRules(ctx)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	known, err := readDirectory(ctx)
	if err != nil {
		return nil, err
	}
	written := make([]packageRule, len(rules))
	for index, rule := range rules {
		written[index] = known.export(rule)
	}
	return written, nil
}

func (d *directory) export(rule *Rule) packageRule {
	written := packageRule{Key: rule.Key, Name: rule.Name, Description: rule.Description, RecordType: rule.RecordType, Strategy: string(rule.Strategy), Active: rule.Active}
	for _, member := range rule.Members {
		if email, known := d.emailByUser[member.UserID]; known {
			written.Members = append(written.Members, packageMember{Email: email, Weight: member.Weight})
		}
	}
	if rule.Routing == nil {
		return written
	}
	written.Routing = &packageRouting{Field: rule.Routing.Field, Fallback: string(rule.Routing.Fallback), Routes: make([]packageRoute, len(rule.Routing.Routes))}
	for index, route := range rule.Routing.Routes {
		target := packageRoute{Values: route.Values, Queue: route.Queue}
		if route.TeamID != nil {
			if name, known := d.nameByTeam[*route.TeamID]; known {
				target.Team = &name
			}
		}
		for _, user := range route.UserIDs {
			if email, known := d.emailByUser[user]; known {
				target.Users = append(target.Users, email)
			}
		}
		written.Routing.Routes[index] = target
	}
	return written
}

func checkPackage(ctx context.Context, _ *configuration.Package, content []packageRule, issues *portable.Issues) error {
	if len(content) > mostPackageRules {
		issues.Add("", "too_many_rules", fmt.Sprintf("a package can have at most %d lead distribution rules", mostPackageRules))
	}
	problem, err := ownership(ctx)
	if err != nil {
		return err
	}
	keys := map[string]bool{}
	for index := range content {
		rule, path := &content[index], strconv.Itoa(index)+"."
		issues.Key(rule.Key, path+"key", keys)
		if length := utf8.RuneCountInString(strings.TrimSpace(rule.Name)); length == 0 || length > longestName {
			issues.Add(path+"name", "invalid_name", fmt.Sprintf("must have between 1 and %d characters", longestName))
		}
		if rule.Description != nil && utf8.RuneCountInString(*rule.Description) > longestDescription {
			issues.Add(path+"description", "invalid_description", fmt.Sprintf("must have at most %d characters", longestDescription))
		}
		if problem(strings.TrimSpace(rule.RecordType)) != "" {
			issues.Add(path+"record_type", "invalid_record_type", "must be a registered entity with an owner")
		}
		if !slices.Contains(Strategy("").Choices(), strings.TrimSpace(rule.Strategy)) {
			issues.Add(path+"strategy", "invalid_strategy", "must be round_robin, weighted or least_loaded")
		}
		rule.checkMembers(path, issues)
		if rule.Routing != nil {
			rule.Routing.check(path+"routing.", issues)
		}
	}
	return nil
}

func ownership(ctx context.Context) (problem func(kind string) string, err error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return func(kind string) string {
		switch entity := registry.Find(kind); {
		case entity == nil && !app.Custom(kind):
			return fmt.Sprintf("the record type %s is not available", kind)
		case entity != nil && entity.OwnerColumn == "":
			return fmt.Sprintf("the record type %s has no owner", kind)
		}
		return ""
	}, nil
}

func (r *packageRule) checkMembers(path string, issues *portable.Issues) {
	if len(r.Members) > mostMembers {
		issues.Add(path+"members", "too_many_members", fmt.Sprintf("must have at most %d members", mostMembers))
	}
	seen := map[string]bool{}
	for index, member := range r.Members {
		at, email := fmt.Sprintf("%smembers.%d.", path, index), folded(member.Email)
		if !strings.Contains(email, "@") {
			issues.Add(at+"email", "invalid_email", "must be the e-mail of a user")
		} else if seen[email] {
			issues.Add(at+"email", "duplicated_member", "is declared more than once")
		}
		seen[email] = true
		if member.Weight < leastWeight || member.Weight > mostWeight {
			issues.Add(at+"weight", "invalid_weight", fmt.Sprintf("must be between %d and %d", leastWeight, mostWeight))
		}
	}
	if r.Routing == nil && len(r.Members) == 0 {
		issues.Add(path+"members", "members_required", "must have at least one member (or routes with fallback none)")
	}
	if r.Routing == nil {
		return
	}
	if strings.TrimSpace(r.Routing.Field) == "" {
		issues.Add(path+"routing.field", "invalid_field", required)
	}
	switch fallback := strings.TrimSpace(r.Routing.Fallback); {
	case !slices.Contains(Fallback("").Choices(), fallback):
		issues.Add(path+"routing.fallback", "invalid_fallback", "must be members or none")
	case fallback == string(toMembers) && len(r.Members) == 0:
		issues.Add(path+"members", "members_required", "must have at least one member (or routes with fallback none)")
	}
}

func (r *packageRouting) check(path string, issues *portable.Issues) {
	if len(r.Routes) > mostRoutes {
		issues.Add(path+"routes", "too_many_routes", fmt.Sprintf("must have at most %d routes", mostRoutes))
	}
	invalid := func(value string) bool {
		return strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > longestRouteValue
	}
	for index, route := range r.Routes {
		at := fmt.Sprintf("%sroutes.%d.", path, index)
		if len(route.Values) == 0 || len(route.Values) > mostRouteValues || slices.ContainsFunc(route.Values, invalid) {
			issues.Add(at+"values", "invalid_values", fmt.Sprintf("must have between 1 and %d non-empty values of at most %d characters", mostRouteValues, longestRouteValue))
		}
		if route.Team == nil && len(route.Users) == 0 {
			issues.Add(at+"team", "route_target_required", "a route needs a team or users")
		}
		if len(route.Users) > mostRouteUsers {
			issues.Add(at+"users", "too_many_users", fmt.Sprintf("must have at most %d users", mostRouteUsers))
		}
	}
}

type planner struct {
	*directory
	problem func(kind string) string
	author  string
	at      time.Time
	missing []string
}

func steps(ctx context.Context, _ *configuration.Package, content []packageRule, at time.Time) ([]portable.Step, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	problem, err := ownership(ctx)
	if err != nil {
		return nil, err
	}
	known, err := readDirectory(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := allRules(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]*Rule, len(existing))
	for _, rule := range existing {
		byKey[rule.Key] = rule
	}
	planned := make([]portable.Step, len(content))
	for index := range content {
		p := &planner{directory: known, problem: problem, author: scope.UserID, at: at}
		planned[index] = p.step(&content[index], byKey[content[index].Key])
	}
	return planned, nil
}

func (p *planner) step(entry *packageRule, current *Rule) portable.Step {
	rule := p.build(entry, current)
	disabled := rule.Active && rule.needsMembers() && len(rule.Members) == 0
	rule.Active = rule.Active && !disabled
	step := portable.Step{Item: configuration.NewItem(sectionKey, contract.Rule, entry.Key, rule.Name), Resolves: contract.Rule, ID: rule.ID, Write: written(rule.insert)}
	changes := p.snapshot(rule).New()
	if current != nil {
		step.Write, changes = written(rule.update), configuration.Diff(p.snapshot(current), p.snapshot(rule))
	}
	switch problem := p.problem(rule.RecordType); {
	case problem != "":
		step.Item = step.Item.Conflicting(changes, "assignment_record_type_unavailable", problem, false)
	case disabled || len(p.missing) > 0:
		step.Item = step.Item.Conflicting(changes, "assignment_members_missing", p.absence(disabled), true)
	case current != nil:
		step.Item = step.Item.Compared(changes)
	default:
		step.Item = step.Item.Created(changes)
	}
	return step
}

func written(write func(context.Context, *database.Tx) error) func(context.Context, *database.Tx, *configuration.Run) error {
	return func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error { return write(ctx, tx) }
}

func (p *planner) absence(disabled bool) string {
	message := "the rule has no members in this organization"
	if len(p.missing) > 0 {
		message = "not found in this organization and left out of the rule: " + strings.Join(p.missing, ", ")
	}
	if disabled {
		message += "; the rule is installed inactive until members are added"
	}
	return message
}

func (p *planner) lookup(known map[string]string, written, label string) *string {
	id, found := known[folded(written)]
	if found {
		return &id
	}
	if !slices.Contains(p.missing, label) {
		p.missing = append(p.missing, label)
	}
	return nil
}

func (p *planner) build(entry *packageRule, current *Rule) *Rule {
	rule := &Rule{ID: clock.NewID(), Key: entry.Key, Strategy: roundRobin, CreatedBy: &p.author, CreatedAt: clock.Moment{Time: p.at}}
	if current != nil {
		*rule = *current
	}
	rule.Name, rule.Description, rule.RecordType = strings.TrimSpace(entry.Name), trimmed(entry.Description), strings.TrimSpace(entry.RecordType)
	rule.Active, rule.UpdatedAt = entry.Active, clock.Moment{Time: p.at}
	if strategy := strings.TrimSpace(entry.Strategy); slices.Contains(Strategy("").Choices(), strategy) {
		rule.Strategy = Strategy(strategy)
	}
	members := []Member{}
	for _, written := range entry.Members {
		user := p.lookup(p.userByEmail, written.Email, written.Email)
		if user == nil || slices.ContainsFunc(members, func(known Member) bool { return known.UserID == *user }) {
			continue
		}
		member := Member{UserID: *user}
		if previous := rule.member(*user); previous != nil {
			member = *previous
		}
		member.Weight = min(max(written.Weight, leastWeight), mostWeight)
		members = append(members, member)
	}
	rule.Members, rule.Routing = members, nil
	if entry.Routing != nil {
		rule.Routing = p.routing(entry.Routing)
	}
	return rule
}

func (p *planner) routing(written *packageRouting) *Routing {
	routing := &Routing{Field: strings.TrimSpace(written.Field), Routes: []Route{}, Fallback: toMembers}
	if fallback := strings.TrimSpace(written.Fallback); slices.Contains(Fallback("").Choices(), fallback) {
		routing.Fallback = Fallback(fallback)
	}
	for _, target := range written.Routes {
		route := Route{Values: filledValues(target.Values), UserIDs: []string{}, Queue: target.Queue}
		if target.Team != nil {
			route.TeamID = p.lookup(p.teamByName, *target.Team, "team "+*target.Team)
		}
		for _, email := range target.Users {
			if user := p.lookup(p.userByEmail, email, email); user != nil && !slices.Contains(route.UserIDs, *user) {
				route.UserIDs = append(route.UserIDs, *user)
			}
		}
		if route.TeamID != nil || len(route.UserIDs) > 0 {
			routing.Routes = append(routing.Routes, route)
		}
	}
	return routing
}

func (d *directory) snapshot(rule *Rule) configuration.Snapshot {
	emails := func(users []string) []string {
		written := make([]string, len(users))
		for index, user := range users {
			written[index] = d.email(user)
		}
		return written
	}
	members := make([]any, len(rule.Members))
	for index, member := range rule.Members {
		members[index] = map[string]any{"email": d.email(member.UserID), "weight": member.Weight}
	}
	var routing any
	if rule.Routing != nil {
		routes := make([]any, len(rule.Routing.Routes))
		for index, route := range rule.Routing.Routes {
			routes[index] = map[string]any{"values": route.Values, "team": d.team(route.TeamID), "users": emails(route.UserIDs), "queue": route.Queue}
		}
		routing = map[string]any{"field": rule.Routing.Field, "fallback": rule.Routing.Fallback, "routes": routes}
	}
	return configuration.Snapshot{
		{Name: "name", Value: rule.Name}, {Name: "description", Value: rule.Description}, {Name: "record_type", Value: rule.RecordType},
		{Name: "strategy", Value: rule.Strategy}, {Name: "is_active", Value: rule.Active}, {Name: "members", Value: members}, {Name: "routing", Value: routing},
	}
}

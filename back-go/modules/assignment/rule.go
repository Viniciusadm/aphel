package assignment

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/fault"
	"aphel/payload"
)

const (
	leastWeight        = 1
	mostWeight         = 100
	mostMembers        = 200
	mostRoutes         = 50
	mostRouteValues    = 50
	mostRouteUsers     = 100
	longestRouteValue  = 255
	longestName        = 140
	longestDescription = 2000
	required           = "is required"
)

type Strategy string

const (
	roundRobin  Strategy = "round_robin"
	weighted    Strategy = "weighted"
	leastLoaded Strategy = "least_loaded"
)

func (Strategy) Choices() []string {
	return []string{string(roundRobin), string(weighted), string(leastLoaded)}
}

type Fallback string

const (
	toMembers   Fallback = "members"
	toNobody    Fallback = "none"
	toFieldTeam Fallback = "field_team"
)

func (Fallback) Choices() []string {
	return []string{string(toMembers), string(toNobody), string(toFieldTeam)}
}

type Member struct {
	UserID    string        `json:"user_id"`
	Weight    uint32        `json:"weight"`
	Away      bool          `json:"away"`
	AwayFrom  *clock.Moment `json:"away_from"`
	AwayUntil *clock.Moment `json:"away_until"`
}

func (m *Member) awayAt(at time.Time) bool {
	return m.Away && (m.AwayFrom == nil || !m.AwayFrom.After(at)) && (m.AwayUntil == nil || at.Before(m.AwayUntil.Time))
}

type Route struct {
	Values  []string `json:"values"`
	TeamID  *string  `json:"team_id"`
	UserIDs []string `json:"user_ids"`
	Queue   bool     `json:"queue"`
}

func (r *Route) matches(values []string) bool {
	return slices.ContainsFunc(r.Values, func(value string) bool {
		return slices.Contains(values, strings.ToLower(strings.TrimSpace(value)))
	})
}

type Routing struct {
	Field    string   `json:"field"`
	Routes   []Route  `json:"routes"`
	Fallback Fallback `json:"fallback"`
}

type Rule struct {
	ID          string        `json:"id"`
	Key         string        `json:"key"`
	Name        string        `json:"name"`
	Description *string       `json:"description"`
	RecordType  string        `json:"record_type"`
	Strategy    Strategy      `json:"strategy"`
	Active      bool          `json:"is_active"`
	Members     []Member      `json:"members"`
	Routing     *Routing      `json:"routing"`
	Sequence    uint64        `json:"assignments"`
	LastUserID  *string       `json:"last_user_id"`
	LastAt      *clock.Moment `json:"last_assigned_at"`
	CreatedBy   *string       `json:"created_by"`
	CreatedAt   clock.Moment  `json:"created_at"`
	UpdatedAt   clock.Moment  `json:"updated_at"`
}

func (r *Rule) needsMembers() bool { return r.Routing == nil || r.Routing.Fallback == toMembers }

func (r *Rule) member(user string) *Member {
	index := slices.IndexFunc(r.Members, func(known Member) bool { return known.UserID == user })
	if index < 0 {
		return nil
	}
	return &r.Members[index]
}

func (r *Rule) users() []string {
	var ids []string
	for _, member := range r.Members {
		ids = append(ids, member.UserID)
	}
	if r.Routing != nil {
		for _, route := range r.Routing.Routes {
			ids = append(ids, route.UserIDs...)
		}
	}
	return ids
}

func (r *Rule) audited() any {
	members := make([]map[string]any, len(r.Members))
	offset := func(moment *clock.Moment) *string {
		if moment == nil {
			return nil
		}
		return new(clock.Offset(moment.Time))
	}
	for index, member := range r.Members {
		members[index] = map[string]any{
			"user_id": member.UserID, "weight": member.Weight, "away": member.Away, "away_from": offset(member.AwayFrom), "away_until": offset(member.AwayUntil),
		}
	}
	return map[string]any{
		"key": r.Key, "name": r.Name, "description": r.Description, "record_type": r.RecordType, "strategy": r.Strategy, "is_active": r.Active,
		"members": members, "routing": r.Routing,
	}
}

type memberRequest struct {
	_         payload.Strict
	UserID    string  `json:"user_id"`
	Weight    *uint32 `json:"weight"`
	Away      bool    `json:"away,default"`
	AwayFrom  *string `json:"away_from"`
	AwayUntil *string `json:"away_until"`
}

type routeRequest struct {
	_       payload.Strict
	Values  []string `json:"values"`
	TeamID  *string  `json:"team_id"`
	UserIDs []string `json:"user_ids,default"`
	Queue   bool     `json:"queue,default"`
}

type routingRequest struct {
	_        payload.Strict
	Field    string         `json:"field"`
	Routes   []routeRequest `json:"routes"`
	Fallback *Fallback      `json:"fallback"`
}

func trimmed(written *string) *string {
	if written == nil {
		return nil
	}
	if text := strings.TrimSpace(*written); text != "" {
		return &text
	}
	return nil
}

func parseUser(written, path string, problems *fault.Problems) (string, bool) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		problems.Check(path, "must be a valid user id")
	}
	return id, valid
}

func parseInstant(written *string, path string, problems *fault.Problems) *clock.Moment {
	text := trimmed(written)
	if text == nil {
		return nil
	}
	moment, problem := payload.ParseMoment(*text)
	if problem != "" {
		problems.Check(path, "must be an ISO-8601 date and time")
		return nil
	}
	return &clock.Moment{Time: moment.UTC().Truncate(time.Microsecond)}
}

func parseMembers(requests []memberRequest, problems *fault.Problems) []Member {
	members := []Member{}
	if len(requests) > mostMembers {
		problems.Check("members", fmt.Sprintf("must have at most %d members", mostMembers))
		return members
	}
	seen := map[string]bool{}
	for index, request := range requests {
		path := fmt.Sprintf("members.%d.", index)
		user, valid := parseUser(request.UserID, path+"user_id", problems)
		if !valid {
			continue
		}
		if seen[user] {
			problems.Check(path+"user_id", "is repeated")
			continue
		}
		seen[user] = true
		member := Member{UserID: user, Weight: leastWeight, Away: request.Away}
		if request.Weight != nil {
			member.Weight = *request.Weight
		}
		if member.Weight < leastWeight || member.Weight > mostWeight {
			problems.Check(path+"weight", fmt.Sprintf("must be between %d and %d", leastWeight, mostWeight))
		}
		member.AwayFrom = parseInstant(request.AwayFrom, path+"away_from", problems)
		member.AwayUntil = parseInstant(request.AwayUntil, path+"away_until", problems)
		if member.AwayFrom != nil && member.AwayUntil != nil && !member.AwayUntil.After(member.AwayFrom.Time) {
			problems.Check(path+"away_until", "must be after away_from")
		}
		members = append(members, member)
	}
	return members
}

func (r *routingRequest) parse(problems *fault.Problems) *Routing {
	routing := &Routing{Field: strings.TrimSpace(r.Field), Fallback: toMembers}
	if routing.Field == "" {
		problems.Check("routing.field", required)
	}
	least := 1
	if r.Fallback != nil {
		routing.Fallback = *r.Fallback
	}
	if routing.Fallback == toFieldTeam {
		least = 0
	}
	if len(r.Routes) < least || len(r.Routes) > mostRoutes {
		problems.Check("routing.routes", fmt.Sprintf("must have between %d and %d routes", least, mostRoutes))
		return nil
	}
	routing.Routes = make([]Route, len(r.Routes))
	for index := range r.Routes {
		routing.Routes[index] = r.Routes[index].parse(fmt.Sprintf("routing.routes.%d", index), problems)
	}
	return routing
}

func filledValues(written []string) []string {
	values := []string{}
	for _, value := range written {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func (r *routeRequest) parse(path string, problems *fault.Problems) Route {
	route := Route{Values: filledValues(r.Values), UserIDs: []string{}, Queue: r.Queue}
	if len(route.Values) == 0 || len(route.Values) > mostRouteValues {
		problems.Check(path+".values", fmt.Sprintf("must have between 1 and %d values", mostRouteValues))
	}
	if slices.ContainsFunc(route.Values, func(value string) bool { return utf8.RuneCountInString(value) > longestRouteValue }) {
		problems.Check(path+".values", fmt.Sprintf("each value must have at most %d characters", longestRouteValue))
	}
	if written := trimmed(r.TeamID); written != nil {
		if id, valid := clock.ParseID(*written); valid {
			route.TeamID = &id
		} else {
			problems.Check(path+".team_id", "must be a valid team id")
		}
	}
	if len(r.UserIDs) > mostRouteUsers {
		problems.Check(path+".user_ids", fmt.Sprintf("must have at most %d users", mostRouteUsers))
	}
	for index, written := range r.UserIDs {
		if user, valid := parseUser(written, fmt.Sprintf("%s.user_ids.%d", path, index), problems); valid && !slices.Contains(route.UserIDs, user) {
			route.UserIDs = append(route.UserIDs, user)
		}
	}
	if route.Queue && route.TeamID == nil {
		problems.Check(path+".queue", "a route that only sets the team must name the team")
	}
	if r.TeamID == nil && len(route.UserIDs) == 0 {
		problems.Check(path, "must name a team or at least one user")
	}
	return route
}

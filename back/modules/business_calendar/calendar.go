package business_calendar

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/fault"
	"aphel/payload"
	"aphel/worktime"
)

const (
	mostCalendars = 50
	mostClosures  = 200
	longestName   = 120

	dateOnly        = time.DateOnly
	invalidZone     = "must be an IANA time zone such as America/Sao_Paulo"
	refusedCalendar = "invalid business calendar"
)

type closureInput struct {
	_      payload.Strict
	Date   string `json:"date"`
	Name   string `json:"name"`
	Yearly bool   `json:"yearly,default"`
}

type saveRequest struct {
	_           payload.Strict
	Name        *string                      `json:"name"`
	Timezone    *string                      `json:"timezone"`
	WeeklyHours *[]worktime.WeeklyHoursEntry `json:"weekly_hours"`
	Closures    *[]closureInput              `json:"closures"`
	TeamIDs     *[]string                    `json:"team_ids"`
	IsDefault   *bool                        `json:"is_default"`
}

type closure struct {
	Date   string `json:"date"`
	Name   string `json:"name"`
	Yearly bool   `json:"yearly"`
}

type settings struct {
	Name        string                      `json:"name"`
	Timezone    string                      `json:"timezone"`
	WeeklyHours []worktime.WeeklyHoursEntry `json:"weekly_hours"`
	Closures    []closure                   `json:"closures"`
	TeamIDs     []string                    `json:"team_ids"`
	IsDefault   bool                        `json:"is_default"`
}

type businessCalendar struct {
	ID string `json:"id"`
	settings
	CreatedAt clock.Instant `json:"created_at"`
	UpdatedAt clock.Instant `json:"updated_at"`
}

func (c *businessCalendar) workingTime() (*worktime.WorkingTime, error) {
	zone, known := clock.Zone(c.Timezone)
	if !known {
		return nil, fault.New(fault.Internal, "", "business calendar "+c.ID+" has an unknown time zone")
	}
	closed := make([]worktime.ClosedDay, len(c.Closures))
	for index, day := range c.Closures {
		date, err := time.Parse(dateOnly, day.Date)
		if err != nil {
			return nil, err
		}
		closed[index] = worktime.ClosedDay{Date: date, Yearly: day.Yearly}
	}
	return worktime.New(zone, worktime.FromEntries(c.WeeklyHours), closed...), nil
}

func tidyName(written string) (name, problem string) {
	name = strings.Join(strings.Fields(written), " ")
	switch {
	case name == "":
		return "", "must not be empty"
	case utf8.RuneCountInString(name) > longestName:
		return "", "must have at most 120 characters"
	}
	return name, ""
}

func checkClosures(written []closureInput, problems *fault.Problems) []closure {
	if len(written) > mostClosures {
		problems.Check("closures", fmt.Sprintf("at most %d closed days", mostClosures))
		return []closure{}
	}
	closures := []closure{}
	seen := map[string]bool{}
	for index, input := range written {
		at := fmt.Sprintf("closures.%d", index)
		date, err := time.Parse(dateOnly, strings.TrimSpace(input.Date))
		if err != nil {
			problems.Check(at+".date", "must be a date as YYYY-MM-DD")
			continue
		}
		name, problem := tidyName(input.Name)
		if problem != "" {
			problems.Check(at+".name", problem)
			continue
		}
		day := date.Format(dateOnly)
		if seen[day] {
			problems.Check(at+".date", "this date is already closed")
			continue
		}
		seen[day] = true
		closures = append(closures, closure{day, name, input.Yearly})
	}
	slices.SortFunc(closures, func(left, right closure) int { return strings.Compare(left.Date, right.Date) })
	return closures
}

func checkTeams(ctx context.Context, written []string, problems *fault.Problems) ([]string, error) {
	ids := []string{}
	for index, input := range written {
		id, valid := clock.ParseID(strings.TrimSpace(input))
		if !valid {
			problems.Check(fmt.Sprintf("team_ids.%d", index), "must be a team id")
			continue
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	existing, err := existingTeams(ctx, ids)
	for index, id := range ids {
		if err == nil && !slices.Contains(existing, id) {
			problems.Check(fmt.Sprintf("team_ids.%d", index), "the team does not exist")
		}
	}
	return ids, err
}

func (r *saveRequest) onto(ctx context.Context, calendar businessCalendar) (*businessCalendar, error) {
	var problems fault.Problems
	if r.Name != nil {
		name, problem := tidyName(*r.Name)
		if problem != "" {
			problems.Check("name", problem)
		}
		calendar.Name = name
	}
	if r.Timezone != nil {
		zone, known := clock.Zone(*r.Timezone)
		if known {
			calendar.Timezone = zone.String()
		} else {
			problems.Check("timezone", invalidZone)
		}
	}
	if r.WeeklyHours != nil {
		calendar.WeeklyHours = worktime.Entries(worktime.Check("weekly_hours", *r.WeeklyHours, &problems))
	}
	if r.Closures != nil {
		calendar.Closures = checkClosures(*r.Closures, &problems)
	}
	if r.TeamIDs != nil {
		teams, err := checkTeams(ctx, *r.TeamIDs, &problems)
		if err != nil {
			return nil, err
		}
		calendar.TeamIDs = teams
	}
	if r.IsDefault != nil {
		calendar.IsDefault = *r.IsDefault
	}
	return &calendar, problems.Failure(refusedCalendar)
}

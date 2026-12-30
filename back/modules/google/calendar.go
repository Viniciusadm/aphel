package google

import (
	"context"
	"net/http"
	"slices"
	"time"

	"aphel/contracts/remote_calendar"
	"aphel/oauth"
	"aphel/worktime"
)

const (
	eventsURL  = "https://www.googleapis.com/calendar/v3/calendars/primary/events"
	pageSize   = "250"
	mostPages  = 20
	busyFields = "items(status,transparency,start,end,attendees(self,responseStatus)),nextPageToken"
)

type moment struct {
	Time string `json:"dateTime,omitempty"`
	Date string `json:"date,omitempty"`
}

func (m *moment) read() (instant *time.Time, allDay bool) {
	if m == nil {
		return nil, false
	}
	if instant = remote_calendar.ParseInstant(m.Time); instant != nil {
		return instant, false
	}
	date, err := time.Parse(time.DateOnly, m.Date)
	if err != nil {
		return nil, false
	}
	return &date, true
}

type attendee struct {
	Email    *string `json:"email"`
	Self     bool    `json:"self"`
	Resource bool    `json:"resource"`
	Answer   string  `json:"responseStatus"`
}

type event struct {
	ID           string     `json:"id"`
	Etag         *string    `json:"etag"`
	Updated      string     `json:"updated"`
	Status       string     `json:"status"`
	Transparency string     `json:"transparency"`
	Summary      string     `json:"summary"`
	Description  string     `json:"description"`
	Start        *moment    `json:"start"`
	End          *moment    `json:"end"`
	Attendees    []attendee `json:"attendees"`
}

type eventPage struct {
	Items    []event `json:"items"`
	NextPage string  `json:"nextPageToken"`
	NextSync *string `json:"nextSyncToken"`
}

func (e *event) remote() remote_calendar.RemoteEvent {
	found := remote_calendar.RemoteEvent{
		ID: e.ID, Etag: e.Etag, UpdatedAt: remote_calendar.ParseInstant(e.Updated), Canceled: e.Status == "cancelled", Title: e.Summary, Description: e.Description,
	}
	found.Start, found.AllDay = e.Start.read()
	found.End, _ = e.End.read()
	for _, invited := range e.Attendees {
		if !invited.Self && !invited.Resource && invited.Email != nil {
			found.Attendees = append(found.Attendees, *invited.Email)
		}
	}
	return found
}

func (e *event) occupies() (span worktime.Span, busy bool) {
	declined := slices.ContainsFunc(e.Attendees, func(invited attendee) bool { return invited.Self && invited.Answer == "declined" })
	start, _ := e.Start.read()
	end, _ := e.End.read()
	if e.Status == "cancelled" || e.Transparency == "transparent" || declined || start == nil || end == nil || !end.After(*start) {
		return span, false
	}
	return worktime.Span{From: *start, To: *end}, true
}

func eachPage(ctx context.Context, token string, incremental bool, parameters []oauth.Parameter, read func(*eventPage)) (complete bool, err error) {
	next := ""
	for range mostPages {
		query := parameters
		if next != "" {
			query = append(slices.Clip(parameters), oauth.Parameter{Name: "pageToken", Value: next})
		}
		page, err := remote_calendar.Send[eventPage](ctx, &remote_calendar.Request{
			Method: http.MethodGet, URL: eventsURL + "?" + oauth.EncodeParameters(query), Token: token, Cursor: incremental,
		})
		if err != nil {
			return false, err
		}
		read(&page)
		if next = page.NextPage; next == "" {
			return true, nil
		}
	}
	return false, nil
}

func changes(ctx context.Context, token, cursor string, window remote_calendar.Window) (*remote_calendar.Changes, error) {
	query := []oauth.Parameter{{Name: "singleEvents", Value: "true"}, {Name: "showDeleted", Value: "true"}, {Name: "maxResults", Value: pageSize}}
	if cursor != "" {
		query = append(query, oauth.Parameter{Name: "syncToken", Value: cursor})
	} else {
		query = append(query, oauth.Parameter{Name: "timeMin", Value: remote_calendar.Instant(window.Start)}, oauth.Parameter{Name: "timeMax", Value: remote_calendar.Instant(window.End)})
	}
	found := &remote_calendar.Changes{}
	complete, err := eachPage(ctx, token, cursor != "", query, func(page *eventPage) {
		for index := range page.Items {
			if page.Items[index].ID != "" {
				found.Events = append(found.Events, page.Items[index].remote())
			}
		}
		if page.NextSync != nil {
			found.Cursor = page.NextSync
		}
	})
	if err != nil {
		return nil, err
	}
	if !complete {
		found.Cursor = nil
	}
	return found, nil
}

func busy(ctx context.Context, token string, from, to time.Time) ([]worktime.Span, error) {
	found := []worktime.Span{}
	_, err := eachPage(ctx, token, false, []oauth.Parameter{
		{Name: "singleEvents", Value: "true"}, {Name: "timeMin", Value: remote_calendar.Instant(from)}, {Name: "timeMax", Value: remote_calendar.Instant(to)},
		{Name: "maxResults", Value: pageSize}, {Name: "fields", Value: busyFields},
	}, func(page *eventPage) {
		for index := range page.Items {
			if span, busy := page.Items[index].occupies(); busy {
				found = append(found, span)
			}
		}
	})
	return found, err
}

type writtenEvent struct {
	Summary     string  `json:"summary"`
	Description *string `json:"description"`
	Start       moment  `json:"start"`
	End         moment  `json:"end"`
}

var events = remote_calendar.Events[event]{
	URL: eventsURL, Query: "?sendUpdates=none", Owner: "Google Calendar", Read: func(answer *event) remote_calendar.RemoteEvent { return answer.remote() },
	Write: func(local *remote_calendar.LocalEvent) any {
		return writtenEvent{local.Title, local.Description, moment{Time: remote_calendar.Instant(local.Start)}, moment{Time: remote_calendar.Instant(local.End)}}
	},
}

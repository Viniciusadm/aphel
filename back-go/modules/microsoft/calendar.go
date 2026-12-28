package microsoft

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aphel/contracts/remote_calendar"
	"aphel/oauth"
	"aphel/worktime"
)

const (
	eventsURL  = graphURL + "/me/events"
	preference = `odata.maxpagesize=100, outlook.timezone="UTC", outlook.body-content-type="text"`
	mostPages  = 50
	graphTime  = "2006-01-02T15:04:05"
	windowTime = graphTime + "Z"
)

type moment struct {
	Time string `json:"dateTime"`
	Zone string `json:"timeZone"`
}

func (m *moment) read() *time.Time {
	if m == nil {
		return nil
	}
	if instant, err := time.Parse(graphTime, m.Time); err == nil {
		return &instant
	}
	return remote_calendar.ParseInstant(m.Time)
}

type body struct {
	Kind    string  `json:"contentType"`
	Content *string `json:"content"`
}

type attendee struct {
	Kind    string `json:"type"`
	Address struct {
		Address *string `json:"address"`
	} `json:"emailAddress"`
}

type event struct {
	ID        string     `json:"id"`
	ChangeKey *string    `json:"changeKey"`
	Updated   string     `json:"lastModifiedDateTime"`
	Removed   any        `json:"@removed"`
	Canceled  bool       `json:"isCancelled"`
	AllDay    bool       `json:"isAllDay"`
	ShowAs    string     `json:"showAs"`
	Subject   string     `json:"subject"`
	Preview   string     `json:"bodyPreview"`
	Body      *body      `json:"body"`
	Start     *moment    `json:"start"`
	End       *moment    `json:"end"`
	Attendees []attendee `json:"attendees"`
}

type eventPage struct {
	Items []event `json:"value"`
	Next  string  `json:"@odata.nextLink"`
	Delta string  `json:"@odata.deltaLink"`
}

func trusted(link string) bool { return strings.HasPrefix(link, graphOrigin) }

func (e *event) remote() remote_calendar.RemoteEvent {
	found := remote_calendar.RemoteEvent{
		ID: e.ID, Etag: e.ChangeKey, UpdatedAt: remote_calendar.ParseInstant(e.Updated), Canceled: e.Removed != nil || e.Canceled, AllDay: e.AllDay,
		Title: e.Subject, Description: e.Preview, Start: e.Start.read(), End: e.End.read(),
	}
	if e.Body != nil && e.Body.Content != nil {
		found.Description = *e.Body.Content
	}
	for _, invited := range e.Attendees {
		if invited.Kind != "resource" && invited.Address.Address != nil {
			found.Attendees = append(found.Attendees, *invited.Address.Address)
		}
	}
	return found
}

func (e *event) occupies() (span worktime.Span, busy bool) {
	start, end := e.Start.read(), e.End.read()
	if e.Canceled || e.ShowAs == "free" || e.ShowAs == "workingElsewhere" || start == nil || end == nil || !end.After(*start) {
		return span, false
	}
	return worktime.Span{From: *start, To: *end}, true
}

func between(from, to time.Time, more ...oauth.Parameter) string {
	return "?" + oauth.EncodeParameters(append([]oauth.Parameter{
		{Name: "startDateTime", Value: from.UTC().Format(windowTime)}, {Name: "endDateTime", Value: to.UTC().Format(windowTime)},
	}, more...))
}

func eachPage(ctx context.Context, token, link string, incremental bool, read func(*eventPage)) error {
	for range mostPages {
		page, err := remote_calendar.Send[eventPage](ctx, &remote_calendar.Request{Method: http.MethodGet, URL: link, Token: token, Prefer: preference, Cursor: incremental})
		if err != nil {
			return err
		}
		read(&page)
		if link = page.Next; page.Delta != "" || !trusted(link) {
			return nil
		}
	}
	return nil
}

func changes(ctx context.Context, token, cursor string, window remote_calendar.Window) (*remote_calendar.Changes, error) {
	link, incremental := cursor, trusted(cursor)
	if !incremental {
		link = graphURL + "/me/calendarView/delta" + between(window.Start, window.End)
	}
	found := &remote_calendar.Changes{}
	err := eachPage(ctx, token, link, incremental, func(page *eventPage) {
		for index := range page.Items {
			if page.Items[index].ID != "" {
				found.Events = append(found.Events, page.Items[index].remote())
			}
		}
		if trusted(page.Delta) {
			found.Cursor = &page.Delta
		}
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

func busy(ctx context.Context, token string, from, to time.Time) ([]worktime.Span, error) {
	found := []worktime.Span{}
	link := graphURL + "/me/calendarView" + between(from, to, oauth.Parameter{Name: "$select", Value: "start,end,showAs,isCancelled"}, oauth.Parameter{Name: "$top", Value: "100"})
	err := eachPage(ctx, token, link, false, func(page *eventPage) {
		for index := range page.Items {
			if span, busy := page.Items[index].occupies(); busy {
				found = append(found, span)
			}
		}
	})
	return found, err
}

type writtenEvent struct {
	Subject string `json:"subject"`
	Body    body   `json:"body"`
	Start   moment `json:"start"`
	End     moment `json:"end"`
}

func instant(written time.Time) moment { return moment{written.UTC().Format(graphTime), "UTC"} }

var events = remote_calendar.Events[event]{
	URL: eventsURL, Prefer: preference, Owner: "Microsoft Graph", Read: func(answer *event) remote_calendar.RemoteEvent { return answer.remote() },
	Write: func(local *remote_calendar.LocalEvent) any {
		content := local.Description
		if content == nil {
			content = new(string)
		}
		return writtenEvent{local.Title, body{"text", content}, instant(local.Start), instant(local.End)}
	},
}

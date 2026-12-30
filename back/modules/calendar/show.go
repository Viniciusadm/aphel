package calendar

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/calendar"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
)

const (
	mostItems   = 1000
	longestSpan = 62 * 24 * time.Hour
)

type shown struct {
	Categories []calendar.Category `json:"categories"`
	From       string              `json:"from"`
	To         string              `json:"to"`
	Timezone   string              `json:"timezone"`
	Total      int                 `json:"total"`
	Truncated  bool                `json:"truncated"`
	Items      []calendar.Entry    `json:"items"`
}

func refuse(message string) error { return fault.New(fault.Validation, "", message) }

func window(wanted *calendar.Query) (from, to time.Time, err error) {
	from, problem := payload.ParseMoment(wanted.From)
	if problem != "" {
		return from, to, refuse("invalid calendar start")
	}
	if to, problem = payload.ParseMoment(wanted.To); problem != "" {
		return from, to, refuse("invalid calendar end")
	}
	if !to.After(from) || to.Sub(from) > longestSpan {
		return from, to, refuse("calendar range must be positive and at most 62 days")
	}
	return from, to, nil
}

func show(ctx context.Context, wanted *calendar.Query) (*shown, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	from, to, err := window(wanted)
	if err != nil {
		return nil, err
	}
	sources, err := module.Extensions[*calendar.Source](ctx)
	if err != nil {
		return nil, err
	}
	if wanted.Source != nil && !slices.ContainsFunc(sources, func(source *calendar.Source) bool { return source.Key == *wanted.Source }) {
		return nil, refuse("unknown calendar source")
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	answer := &shown{Categories: []calendar.Category{}, From: wanted.From, To: wanted.To, Timezone: zone.String(), Items: []calendar.Entry{}}
	for _, source := range sources {
		categories, err := source.Categories(ctx)
		if err != nil {
			return nil, err
		}
		for _, category := range categories {
			category.Source = source.Key
			answer.Categories = append(answer.Categories, category)
		}
		if wanted.Source != nil && *wanted.Source != source.Key {
			continue
		}
		batch, err := source.Entries(ctx, wanted)
		if err != nil {
			return nil, err
		}
		answer.Total, answer.Truncated = answer.Total+batch.Total, answer.Truncated || batch.Truncated
		if err := answer.take(source.Key, batch.Items, from, to); err != nil {
			return nil, err
		}
	}
	answer.arrange()
	return answer, nil
}

func (s *shown) take(source string, items []calendar.Entry, from, to time.Time) error {
	for _, item := range items {
		start, problem := payload.ParseMoment(item.DueAt)
		if problem != "" {
			return fault.New(fault.Configuration, "", "calendar source "+source+" returned an invalid start time")
		}
		if start.Before(from) || !start.Before(to) {
			continue
		}
		item.Source, item.Category.Source = source, source
		item.ID, item.DueAt = source+":"+item.RecordID, clock.Micros(start)
		s.Items = append(s.Items, item)
	}
	return nil
}

func (s *shown) arrange() {
	slices.SortStableFunc(s.Categories, func(left, right calendar.Category) int {
		return cmp.Or(strings.Compare(left.Source, right.Source), strings.Compare(left.ID, right.ID))
	})
	slices.SortFunc(s.Items, func(left, right calendar.Entry) int {
		return cmp.Or(strings.Compare(left.DueAt, right.DueAt), strings.Compare(left.ID, right.ID))
	})
	if len(s.Items) > mostItems {
		s.Items, s.Truncated = s.Items[:mostItems], true
	}
}

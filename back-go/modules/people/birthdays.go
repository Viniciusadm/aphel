package people

import (
	"cmp"
	"context"
	"slices"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/native"
	"aphel/period"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	birthday = "birthday"

	firstYear     = 1900
	yearsAtOnce   = 40
	datesAtOnce   = 40
	mostDates     = 1000
	usualPeople   = 10
	unavailable   = "field_unavailable"
	birthdayShown = "ok"
)

func readBirthdays(settings *dashboard.Settings) int {
	return int(settings.Integer("limit", usualPeople, 5, 50))
}

var birthdaysWidget = &dashboard.Widget{
	Key: "birthdays", Title: "Aniversariantes do mês", Category: "overview", Permissions: []access.Permission{people.Read},
	Size: dashboard.Small, IgnoresPeriod: true, Defaults: map[string]any{"limit": usualPeople},
	Normalize: func(settings *dashboard.Settings) { readBirthdays(settings) },
	Data: func(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
		return birthdaysOf(ctx, view, readBirthdays(dashboard.ReadSettings(written)))
	},
}

type birthdayPerson struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Day   int    `json:"day"`
	Today bool   `json:"is_today"`
}

type birthdays struct {
	Status    string           `json:"status"`
	Month     int              `json:"month"`
	Today     int              `json:"today"`
	Label     *string          `json:"field_label"`
	Items     []birthdayPerson `json:"items"`
	Total     int64            `json:"total"`
	Truncated bool             `json:"truncated"`
}

type birthDate struct {
	day   clock.Day
	count int64
}

func birthdaysOf(ctx context.Context, view *dashboard.View, limit int) (*birthdays, error) {
	today := period.LocalDay(view.Now, view.Zone)
	shown := &birthdays{Status: unavailable, Month: int(today.Month()), Today: today.Day(), Items: []birthdayPerson{}}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, owner)
	if err != nil {
		return nil, err
	}
	known := set.Active(birthday)
	if known == nil || known.Type != field.Date {
		return shown, nil
	}
	dates, truncated, err := datesIn(ctx, today)
	if fault.Is(err, fields.CodeNotAccessible) {
		return shown, nil
	}
	if err != nil {
		return nil, err
	}
	shown.Status, shown.Label, shown.Truncated = birthdayShown, &known.Label, truncated
	for _, date := range dates {
		shown.Total += date.count
	}
	ids, err := born(ctx, owner, upcoming(dates, today.Day(), limit), limit)
	if err != nil {
		return nil, err
	}
	items, err := records.Listed(ctx, owner, ids)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		day, dated := birthOf(item)
		if !dated {
			continue
		}
		name, _ := item[nameField].(string)
		shown.Items = append(shown.Items, birthdayPerson{item["id"].(string), name, day.Day(), day.Day() == today.Day()})
	}
	slices.SortStableFunc(shown.Items, func(left, right birthdayPerson) int {
		return cmp.Or(cmp.Compare(left.Day, right.Day), cmp.Compare(left.Name, right.Name))
	})
	return shown, nil
}

func birthOf(item record.Values) (clock.Day, bool) {
	written, _ := item[birthday].(string)
	if custom, held := item[fields.CustomPrefix].(record.Values); written == "" && held {
		written, _ = custom[birthday].(string)
	}
	return clock.ParseDay(written)
}

func datesIn(ctx context.Context, today time.Time) (dates []birthDate, truncated bool, err error) {
	by, most := query.GroupBy{Field: birthday, Granularity: new(period.Granularity)}, uint32(mostDates)
	*by.Granularity = period.ByDay
	for start := firstYear; start <= today.Year(); start += yearsAtOnce {
		var months []query.Filter
		for year := start; year <= min(start+yearsAtOnce-1, today.Year()); year++ {
			first := time.Date(year, today.Month(), 1, 0, 0, 0, 0, time.UTC)
			months = append(months, *query.Where(birthday, "between", []any{first.Format(time.DateOnly), first.AddDate(0, 1, -1).Format(time.DateOnly)}))
		}
		found, err := query.RunAggregate(ctx, &query.Aggregate{Type: kind, Filter: query.Or(months...), Groups: []query.GroupBy{by}, Limit: &most})
		if err != nil {
			return nil, false, err
		}
		truncated = truncated || found.Truncated
		for _, row := range found.Rows {
			if len(row.Groups) == 0 || row.Groups[0].Value == nil {
				continue
			}
			if day, valid := clock.ParseDay(*row.Groups[0].Value); valid && day.Month() == today.Month() {
				dates = append(dates, birthDate{day, row.Values[0].IntPart()})
			}
		}
	}
	return dates, truncated, nil
}

func upcoming(dates []birthDate, today, limit int) []birthDate {
	past := func(date birthDate) int { return map[bool]int{true: 1}[date.day.Day() < today] }
	ordered := slices.SortedFunc(slices.Values(dates), func(left, right birthDate) int {
		return cmp.Or(past(left)-past(right), left.day.Day()-right.day.Day(), left.day.Year()-right.day.Year())
	})
	planned := int64(0)
	for index, date := range ordered {
		if planned >= int64(limit) {
			return ordered[:index]
		}
		planned += date.count
	}
	return ordered
}

func born(ctx context.Context, owner *record.Entity, dates []birthDate, limit int) ([]string, error) {
	var ids []string
	for chunk := range slices.Chunk(dates, datesAtOnce) {
		if len(ids) >= limit {
			break
		}
		matches := make([]query.Filter, len(chunk))
		for index, date := range chunk {
			matches[index] = *query.Where(birthday, "eq", date.day.String())
		}
		found, _, err := query.List(ctx, owner, &query.Query{Filter: query.Or(matches...), Sort: query.ParseSort(nameField), Archived: query.WithoutArchived, Limit: limit - len(ids)})
		if err != nil {
			return nil, err
		}
		ids = append(ids, found...)
	}
	return ids, nil
}

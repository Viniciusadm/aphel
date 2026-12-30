package tasks

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"aphel/clock"
	"aphel/contracts/tasks"
	"aphel/fault"
	"aphel/payload"
	"aphel/record"
)

type status string

const (
	open     status = "open"
	done     status = "done"
	canceled status = "canceled"
)

func (status) Choices() []string { return []string{string(open), string(done), string(canceled)} }

type priority string

const (
	low    priority = "low"
	normal priority = "normal"
	high   priority = "high"
	urgent priority = "urgent"
)

func (priority) Choices() []string {
	return []string{string(low), string(normal), string(high), string(urgent)}
}

const (
	longestTitle    = 255
	longestText     = 20_000
	longestDuration = 60 * 24 * 7
	longestReminder = 60 * 24 * 30
	usualReminder   = 60
	mostLinks       = 20
	coordinateScale = 6
	worstAccuracy   = 100_000
	clockSkew       = 5 * time.Minute

	mustBeInstant = "must be an RFC 3339 instant"
	needsDueDate  = "recurring tasks need a due date"
)

func whole(value int64, most int64, field, problem string, problems *fault.Problems) *int {
	if value < 0 || value > most {
		problems.Check(field, problem)
		return nil
	}
	number := int(value)
	return &number
}

func checkedReminder(minutes *int64, problems *fault.Problems) *int {
	if minutes == nil {
		return nil
	}
	return whole(*minutes, longestReminder, "reminder_minutes_before", "must be an integer between 0 and 43200", problems)
}

type locationRequest struct {
	_          payload.Strict
	Latitude   float64  `json:"latitude"`
	Longitude  float64  `json:"longitude"`
	Accuracy   *float64 `json:"accuracy_m"`
	CapturedAt *string  `json:"captured_at"`
}

type place struct {
	latitude, longitude decimal.Decimal
	accuracy            *int64
	capturedAt          time.Time
}

var placeFields = []string{"location_latitude", "location_longitude", "location_accuracy_m", "location_captured_at"}

func (l *locationRequest) check(now time.Time, problems *fault.Problems) *place {
	found := &place{capturedAt: now}
	if l.CapturedAt != nil {
		moment, problem := payload.ParseMoment(*l.CapturedAt)
		if problem != "" {
			problems.Check("location.captured_at", mustBeInstant)
			return nil
		}
		found.capturedAt = moment
	}
	if found.capturedAt.After(now.Add(clockSkew)) {
		problems.Check("location.captured_at", "must not be in the future")
		return nil
	}
	coordinate := func(value, limit float64, field, problem string) decimal.Decimal {
		if value > limit || value < -limit {
			problems.Check(field, problem)
			return decimal.Zero
		}
		return rounded(decimal.NewFromFloat(value))
	}
	found.latitude = coordinate(l.Latitude, 90, "location.latitude", "must be a number between -90 and 90")
	found.longitude = coordinate(l.Longitude, 180, "location.longitude", "must be a number between -180 and 180")
	if l.Accuracy != nil {
		if *l.Accuracy < 0 || *l.Accuracy > worstAccuracy {
			problems.Check("location.accuracy_m", "must be a number of meters between 0 and 100000")
			return nil
		}
		meters := decimal.NewFromFloat(*l.Accuracy).Round(0).IntPart()
		found.accuracy = &meters
	}
	return found
}

func (p *place) onto(values record.Values) {
	for _, key := range placeFields {
		values[key] = nil
	}
	if p == nil {
		return
	}
	values["location_latitude"], values["location_longitude"] = p.latitude.InexactFloat64(), p.longitude.InexactFloat64()
	values["location_captured_at"] = p.capturedAt.UTC().Format(time.RFC3339Nano)
	if p.accuracy != nil {
		values["location_accuracy_m"] = *p.accuracy
	}
}

func mapURL(latitude, longitude string) string {
	return "https://www.openstreetmap.org/?mlat=" + latitude + "&mlon=" + longitude + "#map=17/" + latitude + "/" + longitude
}

func reminderAt(due *time.Time, minutes *int) *time.Time {
	if due == nil || minutes == nil {
		return nil
	}
	at := due.Add(-time.Duration(*minutes) * time.Minute)
	return &at
}

func written(values record.Values, key string) string {
	text, _ := values[key].(string)
	return text
}

func moment(values record.Values, key string) *time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, written(values, key))
	if err != nil {
		return nil
	}
	return &parsed
}

func present(text *string) bool { return text != nil && strings.TrimSpace(*text) != "" }

func momentText(at time.Time) string { return clock.Text(at) }

func sameLink(left, right tasks.Link) bool {
	return left.RecordType == right.RecordType && left.RecordID == right.RecordID
}

func rounded(value decimal.Decimal) decimal.Decimal {
	if -value.Exponent() <= coordinateScale {
		return value
	}
	return value.RoundBank(coordinateScale)
}

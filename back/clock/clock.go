package clock

import (
	"time"

	"github.com/google/uuid"
)

func Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

func Text(moment time.Time) string {
	return moment.UTC().Truncate(time.Second).Format(time.RFC3339)
}

func OptionalText(moment *time.Time) *string {
	if moment == nil {
		return nil
	}
	written := Text(*moment)
	return &written
}

func NewID() string { return uuid.Must(uuid.NewV7()).String() }

func Offset(moment time.Time) string {
	layout := "2006-01-02T15:04:05.000000-07:00"
	switch {
	case moment.Nanosecond() == 0:
		layout = "2006-01-02T15:04:05-07:00"
	case moment.Nanosecond()%int(time.Millisecond) == 0:
		layout = "2006-01-02T15:04:05.000-07:00"
	}
	return moment.UTC().Format(layout)
}

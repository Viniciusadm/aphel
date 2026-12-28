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

package clock

import (
	"database/sql/driver"
	"strings"
	"time"
)

type Exact struct{ Moment }

func ExactText(moment time.Time) string {
	return strings.TrimSuffix(Offset(moment), "+00:00") + "Z"
}

func (e Exact) MarshalJSON() ([]byte, error) { return []byte(`"` + ExactText(e.Time) + `"`), nil }

func (e Exact) Value() (driver.Value, error) { return e.Time, nil }

func ExactAt(moment time.Time) Exact { return Exact{Moment{moment}} }

func OptionalExact(moment *time.Time) *Exact {
	if moment == nil {
		return nil
	}
	exact := ExactAt(*moment)
	return &exact
}

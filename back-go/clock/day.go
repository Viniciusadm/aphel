package clock

import (
	"database/sql/driver"
	"fmt"
	"time"
)

type Day struct{ time.Time }

func DayOf(moment time.Time) Day {
	year, month, day := moment.Date()
	return Day{time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

func ParseDay(text string) (Day, bool) {
	parsed, err := time.Parse(time.DateOnly, text)
	return Day{parsed}, err == nil
}

func (d Day) String() string { return d.Format(time.DateOnly) }

func (d Day) MarshalJSON() ([]byte, error) { return []byte(`"` + d.String() + `"`), nil }

func (d Day) Value() (driver.Value, error) { return d.String(), nil }

func (d *Day) Scan(source any) error {
	moment, ok := source.(time.Time)
	if !ok {
		return fmt.Errorf("a day column answered %T", source)
	}
	*d = DayOf(moment)
	return nil
}

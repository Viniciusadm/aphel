package clock

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

func (d *Day) UnmarshalJSON(content []byte) error {
	var written any
	if err := json.Unmarshal(content, &written); err != nil {
		return err
	}
	return d.Accept(written)
}

func (d *Day) Accept(value any) error {
	written, ok := value.(string)
	if !ok {
		return errors.New("invalid type: expected a formatted date string")
	}
	parsed, err := time.Parse("2006-1-2", strings.TrimSpace(written))
	switch {
	case err == nil:
		*d = Day{parsed}
		return nil
	case strings.Contains(err.Error(), "out of range"):
		return errors.New("input is out of range")
	case strings.Contains(err.Error(), "extra text"):
		return errors.New("trailing input")
	case strings.Trim(written, "0123456789-") == "" && strings.Count(written, "-") < 2:
		return errors.New("premature end of input")
	}
	return errors.New("input contains invalid characters")
}

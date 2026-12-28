package clock

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Moment struct{ time.Time }

func (m Moment) MarshalJSON() ([]byte, error) { return []byte(`"` + Text(m.Time) + `"`), nil }

type Instant struct{ time.Time }

func (i Instant) MarshalJSON() ([]byte, error) {
	return []byte(`"` + Micros(i.Time) + `"`), nil
}

func (m Moment) Value() (driver.Value, error) { return m.Time, nil }

func (m *Moment) Scan(source any) error {
	moment, ok := source.(time.Time)
	if !ok {
		return fmt.Errorf("a date column answered %T", source)
	}
	m.Time = moment
	return nil
}

func ParseID(text string) (string, bool) {
	text = strings.TrimSpace(text)
	parsed, err := uuid.Parse(text)
	if err != nil || strings.HasPrefix(text, `"`) {
		return "", false
	}
	return parsed.String(), true
}

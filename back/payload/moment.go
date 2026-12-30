package payload

import (
	"reflect"
	"strings"
	"time"
)

var (
	momentType    = reflect.TypeFor[time.Time]()
	momentLayouts = []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00"}
)

const expectedMoment = "an RFC 3339 formatted date and time string"

func (s *scanner) moment(target reflect.Value) error {
	found, err := s.scalar()
	if err != nil {
		return err
	}
	written, ok := found.(string)
	if !ok {
		return s.wrong("type", found, expectedMoment)
	}
	parsed, problem := ParseMoment(written)
	if problem != "" {
		return &dataError{message: problem + s.place(s.at)}
	}
	target.Set(reflect.ValueOf(parsed))
	return nil
}

func ParseMoment(written string) (moment time.Time, problem string) {
	var err error
	for _, layout := range momentLayouts {
		if moment, err = time.Parse(layout, strings.ToUpper(written)); err == nil {
			return moment.UTC(), ""
		}
	}
	switch {
	case strings.Contains(err.Error(), "out of range"):
		return moment, "input is out of range"
	case len(written) < len("2006-01-02T15:04:05Z") && strings.Trim(written, "0123456789-:T") == "":
		return moment, "premature end of input"
	}
	return moment, "input contains invalid characters"
}

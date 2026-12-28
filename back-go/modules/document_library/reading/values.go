package reading

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"aphel/clock"
	"aphel/payload"
	"aphel/text"
)

const anyDate = `\b(\d{2}/\d{2}/\d{4})\b`

type Detected struct {
	_          payload.Strict
	IssuedOn   *clock.Day `json:"issued_on"`
	ExpiresOn  *clock.Day `json:"expires_on"`
	Period     *clock.Day `json:"period"`
	Year       *int32     `json:"year"`
	Identifier *string    `json:"identifier"`
}

func (d Detected) Over(found Detected) Detected {
	return Detected{
		IssuedOn: Either(d.IssuedOn, found.IssuedOn), ExpiresOn: Either(d.ExpiresOn, found.ExpiresOn), Period: Either(d.Period, found.Period),
		Year: Either(d.Year, found.Year), Identifier: Either(d.Identifier, found.Identifier),
	}
}

func Either[T any](first, second *T) *T {
	if first != nil {
		return first
	}
	return second
}

func firstCapture(patterns []string, read *Text) string {
	for _, pattern := range patterns {
		compiled, err := Compile(pattern)
		if err != nil {
			continue
		}
		for _, searched := range []string{read.Raw, read.normalized} {
			place := compiled.FindStringSubmatchIndex(searched)
			if place == nil {
				continue
			}
			if len(place) > 2 && place[2] >= 0 {
				place = place[2:]
			}
			if value := strings.TrimSpace(searched[place[0]:place[1]]); value != "" {
				return value
			}
		}
	}
	return ""
}

func dated(year, month, day int) *clock.Day {
	made := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if made.Year() != year || int(made.Month()) != month || made.Day() != day {
		return nil
	}
	return &clock.Day{Time: made}
}

func (v *Vocabulary) date(written string) *clock.Day {
	written = strings.TrimSpace(written)
	for _, layout := range []string{"2/1/2006", "2.1.2006", "2-1-2006", "2006-1-2"} {
		if found, err := time.Parse(layout, written); err == nil {
			return &clock.Day{Time: found}
		}
	}
	if v.LongDate == nil {
		return nil
	}
	compiled, err := compile(*v.LongDate)
	if err != nil {
		return nil
	}
	found := compiled.FindStringSubmatch(text.Fold(written))
	if len(found) < 4 {
		return nil
	}
	day, dayErr := strconv.Atoi(found[1])
	year, yearErr := strconv.Atoi(found[3])
	month := v.month(func(name string) bool { return name == found[2] })
	if dayErr != nil || yearErr != nil || month == 0 {
		return nil
	}
	return dated(year, month, day)
}

func (v *Vocabulary) month(is func(name string) bool) int {
	for index, name := range v.Months {
		if is(name) {
			return index + 1
		}
	}
	return 0
}

func (v *Vocabulary) period(written string) *clock.Day {
	digits, folded := text.Digits(written), text.Fold(written)
	switch len(digits) {
	case 4:
		year, _ := strconv.Atoi(digits)
		return dated(year, v.month(func(name string) bool { return strings.Contains(folded, name) }), 1)
	case 6:
		month, _ := strconv.Atoi(digits[:2])
		year, _ := strconv.Atoi(digits[2:])
		return dated(year, month, 1)
	case 8:
		if found := v.date(written); found != nil {
			return dated(found.Year(), int(found.Month()), 1)
		}
	}
	return nil
}

func (v *Vocabulary) Extract(kind *Kind, read *Text) Detected {
	wanted := &kind.Extraction
	var issued string
	if len(wanted.Issued) > 0 {
		issued = firstCapture(wanted.Issued, read)
	} else if issued = firstCapture(v.Issued, read); issued == "" {
		issued = firstCapture([]string{anyDate}, read)
	}
	found := Detected{IssuedOn: v.date(issued), ExpiresOn: v.date(firstCapture(wanted.Expires, read)), Period: v.period(firstCapture(wanted.Period, read))}
	if year, err := strconv.ParseInt(firstCapture(wanted.Year, read), 10, 32); err == nil {
		read := int32(year)
		found.Year = &read
	}
	if identifier := firstCapture(wanted.Identifier, read); identifier != "" {
		found.Identifier = &identifier
	}
	kind.Expire(&found)
	return found
}

func (k *Kind) Expire(found *Detected) {
	if found.ExpiresOn == nil && found.IssuedOn != nil && k.ValidityDays != nil && k.Validity != None {
		found.ExpiresOn = &clock.Day{Time: found.IssuedOn.AddDate(0, 0, int(*k.ValidityDays))}
	}
}

func (k *Kind) FileName(found *Detected) (string, bool) {
	name := k.NamePattern
	fill := func(place string, value func() (string, bool)) bool {
		if !strings.Contains(name, place) {
			return true
		}
		written, known := value()
		if known {
			name = strings.ReplaceAll(name, place, written)
		}
		return known
	}
	complete := fill("{DDMMAA}", func() (string, bool) { return formatted(Either(found.ExpiresOn, found.IssuedOn), "020106") }) &&
		fill("{MMAAAA}", func() (string, bool) { return formatted(found.Period, "012006") }) &&
		fill("{AAAA}", func() (string, bool) {
			if found.Year != nil {
				return strconv.Itoa(int(*found.Year)), true
			}
			return formatted(Either(found.IssuedOn, found.Period), "2006")
		}) &&
		fill("{XX}", func() (string, bool) {
			if found.Identifier == nil {
				return "", false
			}
			if number, err := strconv.ParseUint(strings.TrimPrefix(*found.Identifier, "+"), 10, 32); err == nil {
				return fmt.Sprintf("%02d", number), true
			}
			return *found.Identifier, true
		}) &&
		fill("{TAL}", func() (string, bool) {
			if found.Identifier == nil {
				return "", false
			}
			return *found.Identifier, true
		})
	return name, complete
}

func formatted(day *clock.Day, layout string) (string, bool) {
	if day == nil {
		return "", false
	}
	return day.Format(layout), true
}

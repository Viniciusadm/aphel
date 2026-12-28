package jobs

import (
	"math/bits"
	"strconv"
	"strings"
	"time"

	"aphel/fault"
)

const (
	firstYear    = 1970
	lastYear     = 2100
	cronFields   = 6
	daysToSearch = 366 * 8
)

type Cron struct {
	text   string
	fields [cronFields]uint64
	years  map[int]bool
}

type cronField struct {
	lowest, highest int
	names           []string
}

var cronShape = [cronFields]cronField{
	{0, 59, nil},
	{0, 59, nil},
	{0, 23, nil},
	{1, 31, nil},
	{1, 12, []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}},
	{1, 7, []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}},
}

var cronNames = map[string]string{
	"@yearly": "0 0 0 1 1 *", "@monthly": "0 0 0 1 * *", "@weekly": "0 0 0 * * 1", "@daily": "0 0 0 * * *", "@hourly": "0 0 * * * *",
}

func ParseCron(written string) (*Cron, error) {
	text := strings.TrimSpace(written)
	expanded := text
	if full, ok := cronNames[text]; ok {
		expanded = full
	}
	parts := strings.Fields(expanded)
	invalid := fault.Newf(fault.Validation, "", "invalid schedule %q: write six fields separated by spaces (seconds, minutes, hours, day of month, month, day of week), for example \"0 30 9 * * *\" for every day at 09:30", text)
	if len(parts) != cronFields && len(parts) != cronFields+1 {
		return nil, invalid
	}
	parsed := &Cron{text: text}
	for index, shape := range cronShape {
		for _, value := range shape.parse(parts[index]) {
			parsed.fields[index] |= 1 << value
		}
		if parsed.fields[index] == 0 {
			return nil, invalid
		}
	}
	if len(parts) > cronFields && parts[cronFields] != "*" && parts[cronFields] != "?" {
		parsed.years = map[int]bool{}
		for _, year := range (cronField{firstYear, lastYear, nil}).parse(parts[cronFields]) {
			parsed.years[year] = true
		}
		if len(parsed.years) == 0 {
			return nil, invalid
		}
	}
	return parsed, nil
}

func (f cronField) parse(text string) []int {
	var values []int
	for part := range strings.SplitSeq(text, ",") {
		chosen, every, stepped := strings.Cut(part, "/")
		step := 1
		if stepped {
			parsed, err := strconv.Atoi(every)
			if err != nil || parsed < 1 {
				return nil
			}
			step = parsed
		}
		first, last, ok := f.span(chosen, stepped)
		if !ok {
			return nil
		}
		for value := first; value <= last; value += step {
			values = append(values, value)
		}
	}
	return values
}

func (f cronField) span(text string, stepped bool) (first, last int, ok bool) {
	if text == "*" || text == "?" {
		return f.lowest, f.highest, true
	}
	from, to, ranged := strings.Cut(text, "-")
	first, ok = f.value(from)
	last = first
	if ok && ranged {
		last, ok = f.value(to)
	} else if stepped {
		last = f.highest
	}
	return first, last, ok && first <= last
}

func (f cronField) value(text string) (int, bool) {
	if parsed, err := strconv.Atoi(text); err == nil {
		return parsed, parsed >= f.lowest && parsed <= f.highest
	}
	for index, name := range f.names {
		if len(text) >= len(name) && strings.EqualFold(text[:len(name)], name) {
			return f.lowest + index, true
		}
	}
	return 0, false
}

func (c *Cron) String() string { return c.text }

func (c *Cron) Next(after time.Time) (time.Time, bool) {
	start := after.Truncate(time.Second).Add(time.Second)
	year, month, day := start.Date()
	for offset := range daysToSearch {
		date := time.Date(year, month, day+offset, 0, 0, 0, 0, start.Location())
		if !c.matchesDay(date) {
			continue
		}
		earliest := [3]int{}
		if offset == 0 {
			earliest = [3]int{start.Hour(), start.Minute(), start.Second()}
		}
		if hour, minute, second, ok := c.firstTime(earliest); ok {
			return time.Date(date.Year(), date.Month(), date.Day(), hour, minute, second, 0, start.Location()), true
		}
	}
	return time.Time{}, false
}

func (c *Cron) matchesDay(date time.Time) bool {
	return (c.years == nil || c.years[date.Year()]) &&
		c.fields[4]&(1<<int(date.Month())) != 0 &&
		c.fields[3]&(1<<date.Day()) != 0 &&
		c.fields[5]&(1<<(int(date.Weekday())+1)) != 0
}

func (c *Cron) firstTime(earliest [3]int) (hour, minute, second int, ok bool) {
	for hour, ok = lowest(c.fields[2], earliest[0]); ok; hour, ok = lowest(c.fields[2], hour+1) {
		from := [2]int{}
		if hour == earliest[0] {
			from = [2]int{earliest[1], earliest[2]}
		}
		for minute, found := lowest(c.fields[1], from[0]); found; minute, found = lowest(c.fields[1], minute+1) {
			second := 0
			if minute == from[0] {
				second = from[1]
			}
			if chosen, done := lowest(c.fields[0], second); done {
				return hour, minute, chosen, true
			}
		}
	}
	return 0, 0, 0, false
}

func lowest(field uint64, from int) (int, bool) {
	left := field >> from << from
	return bits.TrailingZeros64(left), left != 0
}

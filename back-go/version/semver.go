package version

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
)

var (
	complete   = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z.-]+))?(?:\+([0-9A-Za-z.-]+))?$`)
	comparator = regexp.MustCompile(`^(=|>=|>|<=|<|~|\^)?\s*(0|[1-9]\d*)(?:\.(0|[1-9]\d*|[*xX]))?(?:\.(0|[1-9]\d*|[*xX]))?(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	digitsOnly = regexp.MustCompile(`^\d+$`)
)

type Version struct {
	numbers [3]uint64
	before  string
}

func identifiers(text string, numeric bool) bool {
	if text == "" {
		return true
	}
	for part := range strings.SplitSeq(text, ".") {
		if part == "" || numeric && len(part) > 1 && part[0] == '0' && digitsOnly.MatchString(part) {
			return false
		}
	}
	return true
}

func Parse(text string) (Version, bool) {
	parts := complete.FindStringSubmatch(text)
	if parts == nil || !identifiers(parts[4], true) || !identifiers(parts[5], false) {
		return Version{}, false
	}
	found := Version{before: parts[4]}
	for index := range found.numbers {
		number, err := strconv.ParseUint(parts[index+1], 10, 64)
		if err != nil {
			return Version{}, false
		}
		found.numbers[index] = number
	}
	return found, true
}

func Valid(text string) bool {
	_, ok := Parse(text)
	return ok
}

func (v Version) Compare(other Version) int {
	for index, number := range v.numbers {
		if found := cmp.Compare(number, other.numbers[index]); found != 0 {
			return found
		}
	}
	switch {
	case v.before == other.before:
		return 0
	case v.before == "":
		return 1
	case other.before == "":
		return -1
	}
	return comparePrereleases(strings.Split(v.before, "."), strings.Split(other.before, "."))
}

func comparePrereleases(left, right []string) int {
	for index := range min(len(left), len(right)) {
		mine, theirs := digitsOnly.MatchString(left[index]), digitsOnly.MatchString(right[index])
		found := cmp.Compare(left[index], right[index])
		switch {
		case mine && theirs:
			found = cmp.Or(cmp.Compare(len(left[index]), len(right[index])), found)
		case mine:
			found = -1
		case theirs:
			found = 1
		}
		if found != 0 {
			return found
		}
	}
	return cmp.Compare(len(left), len(right))
}

type condition struct {
	operator string
	numbers  []uint64
	before   string
}

type Requirement []condition

func ParseRequirement(text string) (Requirement, bool) {
	text = strings.TrimSpace(text)
	if text == "*" || text == "x" || text == "X" {
		return nil, true
	}
	var conditions Requirement
	for part := range strings.SplitSeq(text, ",") {
		found, ok := parseCondition(strings.TrimSpace(part))
		if !ok {
			return nil, false
		}
		conditions = append(conditions, found)
	}
	return conditions, true
}

func parseCondition(text string) (condition, bool) {
	parts := comparator.FindStringSubmatch(text)
	if parts == nil || !identifiers(parts[5], true) || parts[5] != "" && !digitsOnly.MatchString(parts[4]) {
		return condition{}, false
	}
	found := condition{operator: cmp.Or(parts[1], "^"), before: parts[5]}
	for index, part := range parts[2:5] {
		if part == "" {
			break
		}
		if strings.ContainsAny(part, "*xX") {
			if parts[1] == "" {
				found.operator = "*"
			}
			if index == 1 && digitsOnly.MatchString(parts[4]) {
				return condition{}, false
			}
			break
		}
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return condition{}, false
		}
		found.numbers = append(found.numbers, number)
	}
	return found, true
}

func (c condition) String() string {
	parts := make([]string, len(c.numbers))
	for index, number := range c.numbers {
		parts[index] = strconv.FormatUint(number, 10)
	}
	written := strings.Join(parts, ".")
	if c.operator == "*" {
		return written + ".*"
	}
	if c.before != "" {
		written += "-" + c.before
	}
	return c.operator + written
}

func (r Requirement) String() string {
	if len(r) == 0 {
		return "*"
	}
	parts := make([]string, len(r))
	for index, known := range r {
		parts[index] = known.String()
	}
	return strings.Join(parts, ", ")
}

func (c condition) floor() Version {
	found := Version{before: c.before}
	copy(found.numbers[:], c.numbers)
	return found
}

func (c condition) after(position int) Version {
	found := c.floor()
	found.before = ""
	found.numbers[position]++
	for index := position + 1; index < len(found.numbers); index++ {
		found.numbers[index] = 0
	}
	return found
}

func (c condition) compatibleUntil() Version {
	for index, number := range c.numbers {
		if number > 0 {
			return c.after(index)
		}
	}
	return c.after(len(c.numbers) - 1)
}

func (c condition) accepts(version Version) bool {
	release := Version{numbers: version.numbers}
	atLeast := version.Compare(c.floor()) >= 0
	last := len(c.numbers) - 1
	switch c.operator {
	case ">":
		if last < 2 {
			return release.Compare(c.after(last)) >= 0
		}
		return version.Compare(c.floor()) > 0
	case ">=":
		return atLeast
	case "<":
		return version.Compare(c.floor()) < 0
	case "<=":
		if last < 2 {
			return release.Compare(c.after(last)) < 0
		}
		return version.Compare(c.floor()) <= 0
	case "^":
		return atLeast && release.Compare(c.compatibleUntil()) < 0
	case "~":
		return atLeast && release.Compare(c.after(min(last, 1))) < 0
	case "=":
		if last == 2 {
			return version.Compare(c.floor()) == 0
		}
	}
	return atLeast && release.Compare(c.after(last)) < 0
}

func (r Requirement) Accepts(text string) bool {
	version, ok := Parse(text)
	if !ok {
		return false
	}
	named := version.before == ""
	for _, known := range r {
		if !known.accepts(version) {
			return false
		}
		named = named || known.before != "" && known.floor().numbers == version.numbers
	}
	return named
}


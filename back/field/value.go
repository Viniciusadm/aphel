package field

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aphel/clock"

	"github.com/nyaruka/phonenumbers"
	"github.com/shopspring/decimal"
)

const (
	longestEmail = 254
	mostOptions  = 100

	Required          = "is required"
	ReferenceNotFound = "references a record that does not exist or that you cannot read"
	NotUnique         = "is already used by another record"
	InvalidReference  = "must be a valid id"
	expectedText      = "must be a string"
	expectedList      = "must be a list of option values"

	DayLayout = "2006-01-02"
)

var tooLarge = decimal.New(1, 18)

type Problem string

func (p Problem) Error() string { return string(p) }

func problemf(format string, arguments ...any) error {
	return Problem(fmt.Sprintf(format, arguments...))
}

type Option struct {
	ID       string
	Value    string
	Label    string
	Color    *string
	Position int
	Active   bool
}

type Definition struct {
	ID         string
	RecordType string
	Key        string
	Label      string
	Type       Type
	System     bool
	ColumnName *string
	Required   bool
	Unique     bool
	Searchable bool
	Personal   bool
	Sensitive  bool
	Module     *string
	Active     bool
	Position   int
	Config     Config
	Options    []Option
	UpdatedAt  time.Time
}

func (d *Definition) IsFormula() bool { return d.Config.Result != "" }

func (d *Definition) TypeName() string {
	if d.IsFormula() {
		return Formula
	}
	return string(d.Type)
}

func (d *Definition) OptionWith(value string) *Option {
	return d.option(func(option Option) bool { return option.Value == value })
}

func (d *Definition) OptionByID(id string) *Option {
	return d.option(func(option Option) bool { return option.ID == id })
}

func (d *Definition) option(matches func(Option) bool) *Option {
	index := slices.IndexFunc(d.Options, matches)
	if index < 0 {
		return nil
	}
	return &d.Options[index]
}

func Empty(value any) bool {
	switch value := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(value) == ""
	case []any:
		return len(value) == 0
	}
	return false
}

func (d *Definition) Parse(value any) (any, error) {
	if Empty(value) {
		return nil, nil
	}
	switch d.Type {
	case Number, Currency:
		return d.number(value)
	case Checkbox:
		if _, ok := value.(bool); !ok {
			return nil, Problem("must be true or false")
		}
		return value, nil
	case MultiSelect:
		return each(value, d.activeOption)
	case References:
		return each(value, parseReference)
	}
	text, ok := value.(string)
	if !ok {
		return nil, Problem(expectedText)
	}
	return d.parseText(strings.TrimSpace(text))
}

func (d *Definition) parseText(text string) (any, error) {
	switch d.Type {
	case Date:
		if _, err := time.Parse(DayLayout, text); err != nil {
			return nil, Problem("must be a date in the format YYYY-MM-DD")
		}
		return text, nil
	case DateTime:
		moment, err := time.Parse(time.RFC3339Nano, strings.ToUpper(text))
		if err != nil {
			return nil, Problem("must be an RFC 3339 date and time")
		}
		return moment.UTC(), nil
	case Select:
		return d.activeOption(text)
	case URL:
		return NormalizeURL(text)
	case Email:
		return NormalizeEmail(text)
	case Phone:
		return NormalizePhone(text, d.Config.PhoneCountry())
	case User, Team, Record, File, Image:
		return parseReference(text)
	}
	return d.freeText(text)
}

func (d *Definition) freeText(text string) (any, error) {
	if d.Config.Mask != "" {
		normalized, ok := d.Config.Mask.Normalize(text)
		if !ok {
			return nil, problemf("must be a valid %s value", d.Config.Mask)
		}
		text = normalized
	}
	if limit := d.Config.LongestText(d.Type); utf8.RuneCountInString(text) > limit {
		return nil, problemf("must have at most %d characters", limit)
	}
	if d.Config.Pattern != "" {
		if shape, err := regexp.Compile(d.Config.Pattern); err != nil || !shape.MatchString(text) {
			return nil, Problem("does not match the expected format")
		}
	}
	if d.Type == Document && !json.Valid([]byte(text)) {
		return nil, Problem("must be valid JSON")
	}
	return text, nil
}

func (d *Definition) number(value any) (any, error) {
	number, err := ParseNumber(value)
	if err != nil {
		return nil, err
	}
	if d.Config.Min != nil && number.LessThan(*d.Config.Min) {
		return nil, problemf("must be greater than or equal to %s", d.Config.Min)
	}
	if d.Config.Max != nil && number.GreaterThan(*d.Config.Max) {
		return nil, problemf("must be less than or equal to %s", d.Config.Max)
	}
	if allowed := d.Config.AllowedDecimals(d.Type); !number.Equal(number.Truncate(int32(allowed))) {
		return nil, problemf("must have at most %d decimal places", allowed)
	}
	return number, nil
}

func ParseNumber(value any) (decimal.Decimal, error) {
	number, ok := decimalOf(value)
	if !ok {
		return number, Problem("must be a number")
	}
	if !number.Abs().LessThan(tooLarge) {
		return number, Problem("is out of the supported range")
	}
	return number, nil
}

func (d *Definition) activeOption(value string) (string, error) {
	option := d.OptionWith(value)
	if option == nil {
		return "", problemf("option %q does not exist", value)
	}
	if !option.Active {
		return "", problemf("option %q is inactive", value)
	}
	return option.ID, nil
}

func parseReference(text string) (string, error) {
	id, ok := clock.ParseID(text)
	if !ok {
		return "", Problem(InvalidReference)
	}
	return id, nil
}

func each(value any, parse func(string) (string, error)) (any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, Problem(expectedList)
	}
	if len(items) > mostOptions {
		return nil, problemf("must have at most %d options", mostOptions)
	}
	found := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, Problem(expectedText)
		}
		id, err := parse(strings.TrimSpace(text))
		if err != nil {
			return nil, err
		}
		if !slices.Contains(found, id) {
			found = append(found, id)
		}
	}
	return found, nil
}

func (d *Definition) JSON(value any) any {
	switch value := value.(type) {
	case decimal.Decimal:
		return DecimalJSON(value)
	case time.Time:
		return MomentText(value)
	case []string:
		return d.list(value)
	case string:
		if d.Type != Select {
			return value
		}
		if option := d.OptionByID(value); option != nil {
			return option.Value
		}
		return nil
	}
	return value
}

func (d *Definition) list(ids []string) any {
	items := []any{}
	if d.Type == References {
		for _, id := range ids {
			items = append(items, id)
		}
		return items
	}
	for _, option := range d.ordered() {
		if slices.Contains(ids, option.ID) {
			items = append(items, option.Value)
		}
	}
	return items
}

func (d *Definition) ordered() []Option {
	return slices.SortedStableFunc(slices.Values(d.Options), func(left, right Option) int {
		if left.Position != right.Position {
			return left.Position - right.Position
		}
		return strings.Compare(left.Value, right.Value)
	})
}

func MomentText(moment time.Time) string {
	layout := "2006-01-02T15:04:05.000000Z"
	switch {
	case moment.Nanosecond() == 0:
		layout = "2006-01-02T15:04:05Z"
	case moment.Nanosecond()%int(time.Millisecond) == 0:
		layout = "2006-01-02T15:04:05.000Z"
	}
	return moment.UTC().Format(layout)
}

func blankOrControl(letter rune) bool { return unicode.IsSpace(letter) || unicode.IsControl(letter) }

func NormalizeEmail(text string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(text))
	local, domain, _ := strings.Cut(email, "@")
	if len(email) > longestEmail || local == "" || !hostShape(domain) || strings.Contains(domain, "@") || strings.Contains(domain, "..") || strings.ContainsFunc(email, blankOrControl) {
		return "", Problem("must be a valid email address")
	}
	return email, nil
}

func hostShape(host string) bool {
	return strings.Contains(host, ".") && !strings.HasPrefix(host, ".") && !strings.HasSuffix(host, ".")
}

func NormalizeURL(text string) (string, error) {
	url := strings.TrimSpace(text)
	lowered := strings.ToLower(url)
	invalid := Problem("must be a valid http or https URL")
	if !strings.HasPrefix(lowered, "http://") && !strings.HasPrefix(lowered, "https://") {
		if strings.Contains(lowered, "://") {
			return "", invalid
		}
		url = "https://" + url
	}
	_, rest, _ := strings.Cut(url, "://")
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	host, _, _ := strings.Cut(rest[strings.LastIndexByte(rest, '@')+1:], ":")
	if utf8.RuneCountInString(url) > longestText || !hostShape(host) && host != "localhost" || strings.ContainsFunc(url, blankOrControl) {
		return "", invalid
	}
	return url, nil
}

func NormalizePhone(text, country string) (string, error) {
	number, err := phonenumbers.Parse(strings.TrimSpace(text), country)
	if err != nil || !phonenumbers.IsValidNumber(number) {
		return "", Problem("must be a valid phone number")
	}
	return phonenumbers.Format(number, phonenumbers.E164), nil
}

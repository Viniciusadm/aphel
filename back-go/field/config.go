package field

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/payload"

	"github.com/nyaruka/phonenumbers"
	"github.com/shopspring/decimal"
)

const (
	longestText     = 1024
	longestLongText = 65_535
	longestDocument = 1_000_000
	longestPattern  = 500
	LongestFormula  = 2000

	mostDecimals     = 6
	currencyDecimals = 2
	defaultCountry   = "BR"
)

type Config struct {
	Min, Max   *decimal.Decimal
	Decimals   *int
	Currency   string
	MaxLength  *int
	Pattern    string
	Mask       Mask
	Country    string
	Target     string
	Default    any
	Expression string
	Result     Type
	TitleCode  bool
}

type property struct {
	name     string
	supports []Type
	value    func(*Config) any
	read     func(*Config, any) string
}

var (
	formulaResults = []Type{Number, Currency, Date, Text, Checkbox}
	withDefault    = []Type{Text, LongText, Number, Currency, Date, DateTime, Select, MultiSelect, Checkbox, URL, Email, Phone, Team, References}
)

func present[T any](value *T, written func(T) any) any {
	if value == nil {
		return nil
	}
	return written(*value)
}

func filled(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func whole(value int) any { return int64(value) }

func decimalProperty(name string, place func(*Config) **decimal.Decimal) property {
	return property{name, []Type{Number, Currency},
		func(c *Config) any { return present(*place(c), DecimalJSON) },
		func(c *Config, value any) string {
			number, ok := decimalOf(value)
			if !ok {
				return "must be a number"
			}
			*place(c) = &number
			return ""
		}}
}

func countProperty(name string, supports []Type, place func(*Config) **int) property {
	return property{name, supports,
		func(c *Config) any { return present(*place(c), whole) },
		func(c *Config, value any) string {
			count, ok := value.(int64)
			if !ok || count < 0 || count > 1<<32-1 {
				return "must be a non-negative integer"
			}
			size := int(count)
			*place(c) = &size
			return ""
		}}
}

func textProperty(name string, supports []Type, place func(*Config) *string) property {
	return property{name, supports,
		func(c *Config) any { return filled(*place(c)) },
		func(c *Config, value any) string {
			text, _ := value.(string)
			if text = strings.TrimSpace(text); text == "" {
				return "must be a non-empty string"
			}
			*place(c) = text
			return ""
		}}
}

var properties = []property{
	decimalProperty("min", func(c *Config) **decimal.Decimal { return &c.Min }),
	decimalProperty("max", func(c *Config) **decimal.Decimal { return &c.Max }),
	countProperty("decimals", []Type{Number, Currency}, func(c *Config) **int { return &c.Decimals }),
	textProperty("currency", []Type{Currency}, func(c *Config) *string { return &c.Currency }),
	countProperty("max_length", []Type{Text, LongText, Document}, func(c *Config) **int { return &c.MaxLength }),
	textProperty("pattern", []Type{Text}, func(c *Config) *string { return &c.Pattern }),
	{"mask", []Type{Text}, func(c *Config) any { return filled(string(c.Mask)) }, readMask},
	textProperty("default_country", []Type{Phone}, func(c *Config) *string { return &c.Country }),
	textProperty("target_record_type", []Type{Record}, func(c *Config) *string { return &c.Target }),
	{"default_value", withDefault, func(c *Config) any { return writtenDefault(c.Default) }, readDefault},
	{"expression", formulaResults, func(c *Config) any {
		if c.Result == "" {
			return nil
		}
		return c.Expression
	}, readExpression},
	{"result_type", formulaResults, func(c *Config) any { return filled(resultName(c.Result)) }, readResult},
	{"title_code", []Type{Text, Number}, func(c *Config) any {
		if c.TitleCode {
			return true
		}
		return nil
	}, readTitleCode},
}

func readMask(c *Config, value any) string {
	name, _ := value.(string)
	if !Mask(name).Known() {
		return "must be one of " + strings.Join(MaskNames, ", ")
	}
	c.Mask = Mask(name)
	return ""
}

func readDefault(c *Config, value any) string {
	if !plain(value) {
		return "must not be an object"
	}
	c.Default = value
	return ""
}

func plain(value any) bool {
	if items, ok := value.([]any); ok {
		return !slices.ContainsFunc(items, func(item any) bool { return !plain(item) })
	}
	_, object := value.(map[string]any)
	return !object
}

func writtenDefault(value any) any {
	switch value := value.(type) {
	case int64, uint64, float64:
		number, _ := decimalOf(value)
		return DecimalJSON(number)
	case []any:
		items := make([]any, len(value))
		for index, item := range value {
			items[index] = writtenDefault(item)
		}
		return items
	}
	return value
}

func readExpression(c *Config, value any) (problem string) {
	text, ok := value.(string)
	if !ok {
		return "must be a string"
	}
	c.Expression = text
	return ""
}

func readResult(c *Config, value any) string {
	name, _ := value.(string)
	kind, ok := ResultType(name)
	if !ok {
		return "must be one of number, currency, date, text, boolean"
	}
	c.Result = kind
	return ""
}

func readTitleCode(c *Config, value any) string {
	flag, ok := value.(bool)
	if !ok {
		return "must be true or false"
	}
	c.TitleCode = flag
	return ""
}

func propertyNamed(name string) *property {
	index := slices.IndexFunc(properties, func(known property) bool { return known.name == name })
	if index < 0 {
		return nil
	}
	return &properties[index]
}

func ParseConfig(value any) (config Config, problems fault.Problems) {
	if value == nil {
		return config, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return config, fault.Problems{{Field: "config", Message: "must be an object"}}
	}
	for _, name := range slices.Sorted(maps.Keys(object)) {
		if object[name] == nil {
			continue
		}
		known := propertyNamed(name)
		if known == nil {
			problems.Check(name, "is not a known configuration")
			continue
		}
		problems.Check(name, known.read(&config, object[name]))
	}
	_, isText := object["expression"].(string)
	resultName, _ := object["result_type"].(string)
	if _, hasResult := ResultType(resultName); isText != hasResult {
		if isText {
			problems.Check("result_type", "is required")
		} else {
			problems.Check("expression", "is required")
		}
	}
	return config, problems
}

func ReadConfig(stored []byte) (Config, error) {
	var value any
	if err := payload.Decode(stored, &value); err != nil {
		return Config{}, err
	}
	config, problems := ParseConfig(value)
	return config, problems.Failure("invalid field configuration")
}

func (c *Config) JSON() map[string]any {
	object := map[string]any{}
	for _, known := range properties {
		if value := known.value(c); value != nil {
			object[known.name] = value
		}
	}
	return object
}

func (c *Config) AllowedDecimals(kind Type) int {
	limit := mostDecimals
	if kind == Currency {
		limit = currencyDecimals
	}
	if c.Decimals != nil {
		limit = min(*c.Decimals, mostDecimals)
	}
	return limit
}

func textLimit(kind Type) int {
	switch kind {
	case LongText:
		return longestLongText
	case Document:
		return longestDocument
	}
	return longestText
}

func (c *Config) LongestText(kind Type) int {
	if c.MaxLength != nil {
		return min(*c.MaxLength, textLimit(kind))
	}
	return textLimit(kind)
}

func (c *Config) PhoneCountry() string {
	if c.Country == "" {
		return defaultCountry
	}
	return c.Country
}

func (c *Config) Problems(kind Type) (problems fault.Problems) {
	for _, known := range properties {
		if known.value(c) != nil && !kind.Among(known.supports...) {
			problems.Check(known.name, fmt.Sprintf("is not supported by %s fields", kind))
		}
	}
	if len(problems) == 0 && c.Result != "" {
		problems = c.formulaProblems(kind)
	}
	if len(problems) > 0 {
		return problems
	}
	if c.Min != nil && c.Max != nil && c.Min.GreaterThan(*c.Max) {
		problems.Check("min", "must be less than or equal to max")
	}
	if c.Decimals != nil && *c.Decimals > mostDecimals {
		problems.Check("decimals", fmt.Sprintf("must be between 0 and %d", mostDecimals))
	}
	if c.Currency != "" && !currencyShape.MatchString(c.Currency) {
		problems.Check("currency", "must be an ISO 4217 code such as BRL")
	}
	if limit := textLimit(kind); c.MaxLength != nil && (*c.MaxLength == 0 || *c.MaxLength > limit) {
		problems.Check("max_length", fmt.Sprintf("must be between 1 and %d", limit))
	}
	if _, err := regexp.Compile(c.Pattern); err != nil || len(c.Pattern) > longestPattern {
		problems.Check("pattern", "must be a valid regular expression")
	}
	if c.Country != "" && !phonenumbers.GetSupportedRegions()[c.Country] {
		problems.Check("default_country", "must be an ISO 3166 country code such as BR")
	}
	if kind == Record && c.Target == "" {
		problems.Check("target_record_type", "is required for record fields")
	}
	return problems
}

var currencyShape = regexp.MustCompile(`^[A-Z]{3}$`)

func (c *Config) formulaProblems(kind Type) (problems fault.Problems) {
	allowed := []string{"expression", "result_type", "decimals", "currency"}
	for _, known := range properties {
		if known.value(c) != nil && !slices.Contains(allowed, known.name) {
			problems.Check(known.name, "is not supported by formula fields")
		}
	}
	if strings.TrimSpace(c.Expression) == "" || utf8.RuneCountInString(c.Expression) > LongestFormula {
		problems.Check("expression", fmt.Sprintf("must have between 1 and %d characters", LongestFormula))
	}
	if c.Result != kind {
		problems.Check("result_type", "does not match the field type")
	}
	return problems
}

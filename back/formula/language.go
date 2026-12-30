package formula

import (
	"fmt"
	"slices"

	"github.com/shopspring/decimal"
)

const (
	codeUnexpectedCharacter = "unexpected_character"
	codeUnterminatedString  = "unterminated_string"
	codeInvalidNumber       = "invalid_number"
	codeUnexpectedToken     = "unexpected_token"
	codeUnexpectedEnd       = "unexpected_end"
	codeTooLong             = "expression_too_long"
	codeTooComplex          = "expression_too_complex"
	codeEmpty               = "empty_expression"
	codeUnknownField        = "unknown_field"
	codeUnknownRelation     = "unknown_relation"
	codeUnknownFunction     = "unknown_function"
	codeUnsupportedField    = "unsupported_field"
	codeWrongArguments      = "wrong_arguments"
	codeTypeMismatch        = "type_mismatch"
	codeOutsideAggregate    = "related_outside_aggregate"
	CodeIncompatible        = "incompatible_result"
	CodeCycle               = "formula_cycle"
	CodeNotAccessible       = "field_not_accessible"
	longestTextValue        = 10_000
	most                    = 28
)

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
}

func (e *Error) Error() string { return e.Describe() }

func (e *Error) Describe() string { return fmt.Sprintf("at position %d: %s", e.Start+1, e.Message) }

type span struct{ start, end int }

func (s span) join(other span) span { return span{min(s.start, other.start), max(s.end, other.end)} }

func (s span) fail(code, message string, arguments ...any) *Error {
	return &Error{code, fmt.Sprintf(message, arguments...), s.start, s.end}
}

type Kind string

const (
	Null    Kind = ""
	Number  Kind = "number"
	Text    Kind = "text"
	Date    Kind = "date"
	Boolean Kind = "boolean"
)

func (k Kind) String() string {
	if k == Null {
		return "null"
	}
	return string(k)
}

type Function struct {
	Name      string `json:"name"`
	Signature string `json:"signature"`
	Category  string `json:"category"`
}

var Functions = []Function{
	{"today", "today()", "date"},
	{"days_between", "days_between(start, end)", "date"},
	{"days_until", "days_until(date)", "date"},
	{"days_since", "days_since(date)", "date"},
	{"add_days", "add_days(date, days)", "date"},
	{"if", "if(condition, then, else)", "logic"},
	{"coalesce", "coalesce(value, fallback, ...)", "logic"},
	{"is_empty", "is_empty(value)", "logic"},
	{"concat", "concat(value, ...)", "text"},
	{"upper", "upper(text)", "text"},
	{"lower", "lower(text)", "text"},
	{"len", "len(text)", "text"},
	{"round", "round(number, decimals)", "number"},
	{"abs", "abs(number)", "number"},
	{"floor", "floor(number)", "number"},
	{"ceil", "ceil(number)", "number"},
	{"min", "min(value, value, ...) | min(relation.field)", "number"},
	{"max", "max(value, value, ...) | max(relation.field)", "number"},
	{"count", "count(relation)", "aggregate"},
	{"sum", "sum(relation.field)", "aggregate"},
	{"avg", "avg(relation.field)", "aggregate"},
}

func known(name string) bool {
	return slices.ContainsFunc(Functions, func(function Function) bool { return function.Name == name })
}

type operation int

const (
	literal operation = iota
	fieldValue
	relatedValue
	negate
	not
	binary
	call
)

type Expression struct {
	operation operation
	value     any
	name      string
	field     string
	operands  []*Expression
	at        span
}

type Aggregate struct {
	Function string
	Relation string
	Field    string
}

func (a Aggregate) Default() any {
	if a.Function == "count" || a.Function == "sum" {
		return decimal.Zero
	}
	return nil
}

func isAggregate(name string, arguments int) bool {
	switch name {
	case "count", "sum", "avg":
		return true
	case "min", "max":
		return arguments == 1
	}
	return false
}

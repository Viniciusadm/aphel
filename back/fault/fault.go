package fault

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type Kind int

const (
	Internal Kind = iota
	Persistence
	Configuration
	Unavailable
	Validation
	Unauthorized
	Forbidden
	NotFound
	Conflict
	RateLimited
	TooLarge
)

const (
	CodeRateLimited = "rate_limited"
	CodeConcurrent  = "concurrent_modification"
)

type Violation struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

type Error struct {
	Kind    Kind
	Code    string
	Message string
	Fields  []Violation
	Details any
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.label(), e.Message, e.Cause)
	}
	return e.label() + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Cause }

func New(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

func Newf(kind Kind, code, format string, arguments ...any) *Error {
	return New(kind, code, fmt.Sprintf(format, arguments...))
}

func Fields(message string, violations ...Violation) *Error {
	return &Error{Kind: Validation, Message: message, Fields: violations}
}

func Field(message, field, problem string) *Error {
	return Fields(message, Violation{Field: field, Message: problem})
}

func (e *Error) WithDetails(details any) *Error {
	e.Details = details
	return e
}

func Limited(message string, wait time.Duration, limit *int) *Error {
	seconds := max(int64(math.Ceil(wait.Seconds())), 1)
	return New(RateLimited, CodeRateLimited, message).
		WithDetails(map[string]any{"retry_after": seconds, "limit": limit})
}

func Wrap(err error, message string) *Error {
	return &Error{Kind: Internal, Message: message, Cause: err}
}

func From(err error) *Error {
	var known *Error
	if errors.As(err, &known) {
		return known
	}
	return Wrap(err, "unexpected error")
}

func Is(err error, code string) bool {
	var known *Error
	return errors.As(err, &known) && known.CodeName() == code
}

func Forbids(err error) bool {
	var known *Error
	return errors.As(err, &known) && known.Kind == Forbidden
}

func (e *Error) Public() string {
	if e.Kind == Internal || e.Kind == Persistence {
		return "internal server error"
	}
	return e.Message
}

func (e *Error) MarshalJSON() ([]byte, error) {
	details := e.Details
	if len(e.Fields) > 0 {
		details = map[string]any{"fields": e.Fields}
	}
	return json.Marshal(map[string]any{
		"error": struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details any    `json:"details"`
		}{e.CodeName(), e.Public(), details},
	})
}

var kinds = map[Kind]struct {
	status int
	code   string
}{
	Internal:      {500, "internal_error"},
	Persistence:   {500, "internal_error"},
	Configuration: {503, "configuration_error"},
	Unavailable:   {503, "unavailable"},
	Validation:    {422, "validation_error"},
	Unauthorized:  {401, "unauthorized"},
	Forbidden:     {403, "forbidden"},
	NotFound:      {404, "not_found"},
	Conflict:      {409, "conflict"},
	RateLimited:   {429, CodeRateLimited},
	TooLarge:      {413, "payload_too_large"},
}

func (e *Error) Status() int { return kinds[e.Kind].status }

func (e *Error) label() string {
	switch {
	case e.Code != "":
		return e.Code
	case e.Kind == Persistence:
		return "persistence error"
	}
	return strings.ReplaceAll(e.CodeName(), "_", " ")
}

func (e *Error) CodeName() string {
	if e.Code != "" {
		return e.Code
	}
	return kinds[e.Kind].code
}

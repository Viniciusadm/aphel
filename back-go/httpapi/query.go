package httpapi

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"aphel/fault"
	"aphel/payload"

	"github.com/google/uuid"
)

type plainError struct {
	status  int
	message string
}

func (e *plainError) Error() string { return e.message }

type queryPair struct{ key, value string }

func pairs(r *http.Request) []queryPair {
	var found []queryPair
	for part := range strings.SplitSeq(r.URL.RawQuery, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		found = append(found, queryPair{decoded(key), decoded(value)})
	}
	return found
}

func decoded(text string) string {
	if plain, err := url.QueryUnescape(text); err == nil {
		return strings.ToValidUTF8(plain, "\uFFFD")
	}
	return text
}

func queryField(field reflect.StructField) (name string, optional bool) {
	return strings.CutSuffix(field.Tag.Get("query"), ",default")
}

func Query[T any](r *http.Request) (T, error) {
	var target T
	value := reflect.ValueOf(&target).Elem()
	given := map[string]string{}
	fields := map[string]bool{}
	for index := range value.NumField() {
		name, _ := queryField(value.Type().Field(index))
		fields[name] = true
	}
	for _, pair := range pairs(r) {
		if !fields[pair.key] {
			continue
		}
		if _, repeated := given[pair.key]; repeated {
			return target, refused("duplicate field `" + pair.key + "`")
		}
		given[pair.key] = pair.value
	}
	for index := range value.NumField() {
		name, optional := queryField(value.Type().Field(index))
		written, present := given[name]
		if optional && !present {
			continue
		}
		if err := assign(value.Field(index), name, written, present); err != nil {
			return target, err
		}
	}
	return target, nil
}

func assign(field reflect.Value, name, written string, present bool) error {
	if field.Kind() == reflect.Pointer {
		if !present {
			return nil
		}
		field.Set(reflect.New(field.Type().Elem()))
		field = field.Elem()
	}
	if !present {
		return refused("missing field `" + name + "`")
	}
	switch field.Kind() {
	case reflect.String:
		if limited, ok := field.Interface().(payload.Choice); ok && !slices.Contains(limited.Choices(), written) {
			return refused(name + ": " + payload.UnknownChoice(written, limited.Choices()))
		}
		field.SetString(written)
	case reflect.Bool:
		if written != "true" && written != "false" {
			return refused(name + ": provided string was not `true` or `false`")
		}
		field.SetBool(written == "true")
	default:
		return assignNumber(field, name, written)
	}
	return nil
}

func assignNumber(field reflect.Value, name, written string) error {
	if field.CanUint() {
		parsed, err := strconv.ParseUint(strings.TrimPrefix(written, "+"), 10, field.Type().Bits())
		if err != nil {
			return refused(name + ": " + numberProblem(written, err))
		}
		field.SetUint(parsed)
		return nil
	}
	parsed, err := strconv.ParseInt(written, 10, field.Type().Bits())
	if err != nil {
		return refused(name + ": " + numberProblem(written, err))
	}
	field.SetInt(parsed)
	return nil
}

func numberProblem(written string, err error) string {
	switch {
	case written == "":
		return "cannot parse integer from empty string"
	case strings.Contains(err.Error(), "out of range") && strings.HasPrefix(written, "-"):
		return "number too small to fit in target type"
	case strings.Contains(err.Error(), "out of range"):
		return "number too large to fit in target type"
	}
	return "invalid digit found in string"
}

func refused(problem string) error {
	return &plainError{http.StatusBadRequest, "Failed to deserialize query string: " + problem}
}

type Page struct {
	Number int
	Size   int
}

const (
	defaultPageSize = 25
	largestPage     = 100
)

type pageQuery struct {
	Page *string `query:"page"`
	Size *string `query:"per_page"`
}

func CheckedQuery[T any](r *http.Request) (T, error) {
	query, err := Query[T](r)
	if err != nil {
		err = fault.New(fault.Validation, "", err.Error())
	}
	return query, err
}

func Pagination(r *http.Request) (Page, error) {
	query, err := CheckedQuery[pageQuery](r)
	if err != nil {
		return Page{}, err
	}
	page := Page{Number: 1, Size: defaultPageSize}
	var violations []fault.Violation
	if !bounded(query.Page, &page.Number, math.MaxUint32) {
		violations = append(violations, fault.Violation{Field: "page", Message: "must be an integer greater than or equal to 1"})
	}
	if !bounded(query.Size, &page.Size, largestPage) {
		violations = append(violations, fault.Violation{Field: "per_page", Message: "must be an integer between 1 and 100"})
	}
	if len(violations) > 0 {
		return page, fault.Fields("invalid pagination parameters", violations...)
	}
	return page, nil
}

func bounded(written *string, target *int, largest uint64) bool {
	if written == nil {
		return true
	}
	parsed, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(*written), "+"), 10, 32)
	*target = int(parsed)
	return err == nil && parsed >= 1 && parsed <= largest
}

type Meta struct {
	Total int `json:"total"`
	Page  int `json:"page"`
	Size  int `json:"per_page"`
}

type Paged[T any] struct {
	Data []T  `json:"data"`
	Meta Meta `json:"meta"`
}

func (p Page) Offset() int { return (p.Number - 1) * p.Size }

func Paginate[T any](w http.ResponseWriter, page Page, rows []T) error {
	total := len(rows)
	first := min(page.Offset(), total)
	last := min(first+page.Size, total)
	return AnswerPage(w, page, total, rows[first:last])
}

func AnswerPage[T any](w http.ResponseWriter, page Page, total int, rows []T) error {
	return JSON(w, http.StatusOK, Paged[T]{append([]T{}, rows...), Meta{total, page.Number, page.Size}})
}

func PathNumber(r *http.Request, name string) (int, error) {
	written := r.PathValue(name)
	number, err := strconv.ParseUint(strings.TrimPrefix(written, "+"), 10, 32)
	if err != nil {
		return 0, &plainError{http.StatusBadRequest, "Invalid URL: Cannot parse `" + written + "` to a `u32`"}
	}
	return int(number), nil
}

func PathID(r *http.Request, name string) (string, error) {
	written := r.PathValue(name)
	parsed, err := uuid.Parse(written)
	if err != nil {
		return "", &plainError{http.StatusBadRequest, "Invalid URL: Cannot parse `" + name + "` with value `" + written + "`: UUID parsing failed: " + idProblem(written)}
	}
	return parsed.String(), nil
}

var idGroups = []int{8, 4, 4, 4, 12}

func idProblem(written string) string {
	for place, character := range written {
		if character != '-' && !strings.ContainsRune("0123456789abcdefABCDEF", character) {
			return fmt.Sprintf("invalid character: found `%c` at %d", character, place)
		}
	}
	groups := strings.Split(written, "-")
	switch len(groups) {
	case 1:
		return fmt.Sprintf("invalid length: found %d", len(written))
	case len(idGroups):
		for index, group := range groups {
			if len(group) != idGroups[index] {
				return fmt.Sprintf("invalid group length in group %d: expected %d, found %d", index, idGroups[index], len(group))
			}
		}
	}
	return fmt.Sprintf("invalid group count: expected 5, found %d", len(groups))
}

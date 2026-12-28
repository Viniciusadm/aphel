package query

import (
	"cmp"
	"net/http"
	"net/url"
	"strings"

	"aphel/fault"
	"aphel/httpapi"
)

const mostBrackets = 50

type parameters struct {
	Filter   *string `query:"filter"`
	Sort     *string `query:"sort"`
	Search   *string `query:"search"`
	Quick    *string `query:"q"`
	Archived *string `query:"archived"`
}

func FromRequest(r *http.Request) (*Query, httpapi.Page, error) {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return nil, page, err
	}
	given, err := httpapi.Query[parameters](r)
	if err != nil {
		return nil, page, fault.New(fault.Validation, "", err.Error())
	}
	var problems fault.Problems
	brackets := bracketFilters(r.URL.RawQuery, &problems)
	query := &Query{Archived: WithoutArchived, Offset: page.Offset(), Limit: page.Size}
	if written := httpapi.Trimmed(given.Filter); written != "" {
		if query.Filter, err = ReadFilter([]byte(written)); err != nil || query.Filter == nil {
			problems.Check("filter", "must be a filter group or condition encoded as JSON")
		}
	}
	if written := httpapi.Trimmed(given.Archived); written != "" {
		query.Archived = Archived(written)
		if query.Archived != WithoutArchived && query.Archived != WithArchived && query.Archived != OnlyArchived {
			problems.Check("archived", "must be exclude, include or only")
		}
	}
	if err := problems.Failure("invalid query"); err != nil {
		return nil, page, err
	}
	if len(brackets) > 0 {
		if query.Filter != nil {
			brackets = append([]Filter{*query.Filter}, brackets...)
		}
		query.Filter = And(brackets...)
	}
	if given.Sort != nil {
		query.Sort = ParseSort(*given.Sort)
	}
	query.Search = cmp.Or(httpapi.Trimmed(given.Search), httpapi.Trimmed(given.Quick))
	return query, page, nil
}

func bracketFilters(raw string, problems *fault.Problems) []Filter {
	var filters []Filter
	for pair := range strings.SplitSeq(raw, "&") {
		written, content, _ := strings.Cut(pair, "=")
		key, value := unescaped(written), strings.TrimSpace(unescaped(content))
		path, found := strings.CutPrefix(key, "filter[")
		if !found {
			continue
		}
		parts := strings.Split(path, "][")
		name := strings.TrimRight(parts[0], "]")
		if name == "" || len(parts) > 2 {
			problems.Check(key, "must be filter[field] or filter[field][operator]")
			continue
		}
		operator := Eq
		if len(parts) == 2 {
			operator = Operator(strings.TrimRight(parts[1], "]"))
		}
		if !operator.Known() {
			problems.Check(key, "unknown filter operator")
			continue
		}
		filters = append(filters, *Where(name, operator, bracketValue(operator, value)))
	}
	if len(filters) > mostBrackets {
		problems.Check("filter", "at most 50 filter[...] conditions are allowed")
	}
	return filters
}

func unescaped(text string) string {
	if decoded, err := url.QueryUnescape(text); err == nil {
		return decoded
	}
	return text
}

func bracketValue(operator Operator, written string) any {
	switch operator.Operand() {
	case NoOperand:
		return nil
	case ListOf, PairOf:
		items := []any{}
		for item := range strings.SplitSeq(written, ",") {
			if item = strings.TrimSpace(item); item != "" {
				items = append(items, item)
			}
		}
		return items
	}
	return written
}

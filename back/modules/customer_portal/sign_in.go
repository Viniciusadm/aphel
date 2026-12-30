package customer_portal

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/contracts/organizations"
	"aphel/contracts/portal"
	"aphel/contracts/site"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/records"
)

const (
	identifierPoint = "customer_portal.login_identifier"
	longestInput    = 100
	mostMatches     = 5
)

type identifier struct {
	Label     map[string]string `json:"label"`
	Field     string            `json:"field"`
	Pattern   string            `json:"pattern"`
	Ignore    string            `json:"ignore,default"`
	Uppercase bool              `json:"uppercase,default"`

	name string
}

func (i *identifier) normalized(input string) (string, bool) {
	value := strings.Map(func(letter rune) rune {
		if strings.ContainsRune(i.Ignore, letter) {
			return -1
		}
		return letter
	}, strings.TrimSpace(input))
	if i.Uppercase {
		value = strings.ToUpper(value)
	}
	pattern, err := regexp.Compile("^(?:" + i.Pattern + ")$")
	if err != nil {
		slog.Warn("invalid sign-in identifier pattern", "name", i.name, "error", err)
		return "", false
	}
	return value, pattern.MatchString(value)
}

func identifiers(ctx context.Context) ([]identifier, error) {
	contributed, err := module.Contributions(ctx, identifierPoint)
	if err != nil {
		return nil, err
	}
	var found []identifier
	for _, known := range contributed {
		var declared identifier
		if err := payload.Decode(json.RawMessage(known.Data), &declared); err != nil {
			slog.WarnContext(ctx, "ignoring an invalid sign-in identifier", "name", known.Name, "error", err)
			continue
		}
		declared.name = known.Name
		found = append(found, declared)
	}
	slices.SortStableFunc(found, func(left, right identifier) int { return cmp.Compare(left.name, right.name) })
	return found, nil
}

func identifierLabels(ctx context.Context) ([]map[string]string, error) {
	known, err := identifiers(ctx)
	labels := make([]map[string]string, len(known))
	for index := range known {
		labels[index] = known[index].Label
	}
	return labels, err
}

func identify(ctx context.Context, input string) (*site.Identity, error) {
	if utf8.RuneCountInString(input) > longestInput {
		return nil, nil
	}
	known, err := identifiers(ctx)
	if err != nil {
		return nil, err
	}
	for index := range known {
		value, matches := known[index].normalized(input)
		if !matches {
			continue
		}
		reaching, err := peopleReaching(ctx, known[index].companies(ctx, value))
		return &site.Identity{Key: portal.Key + ":" + known[index].name + ":" + value, PersonIDs: reaching}, err
	}
	return nil, nil
}

func (i *identifier) companies(ctx context.Context, value string) []string {
	items, _, err := records.Rows(ctx, organizations.Record, &query.Query{Filter: query.Where(i.Field, query.Eq, value), Limit: mostMatches})
	if err != nil {
		slog.WarnContext(ctx, "could not look up a sign-in identifier", "name", i.name, "error", err)
		return nil
	}
	ids := make([]string, len(items))
	for index, item := range items {
		ids[index] = written(item, "id")
	}
	return ids
}

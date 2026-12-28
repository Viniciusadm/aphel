package validation_rules

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/formulas"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/record"
)

const (
	subject  = "validation_rules.subject"
	ruleKind = "validation_rule"

	codeFailed   = "validation_rule_failed"
	codeNotFound = "validation_rule_not_found"

	invalidRule    = "invalid validation rule"
	longestName    = 120
	longestMessage = 500
	longestBase    = 56
	mostRules      = 100
	mostRecords    = 10_000
	widestWindow   = 10_080
	timingProblem  = "must be always, create or update"
	kindProblem    = "does not support validation rules"
)

type Timing string

const (
	Always   Timing = "always"
	Creating Timing = "create"
	Updating Timing = "update"
)

func (t Timing) known() bool { return t == Always || t == Creating || t == Updating }

func (t Timing) applies(mode record.Mode) bool {
	return t == Always || t == Creating && mode == record.Creating || t == Updating && mode == record.Updating
}

type Limit struct {
	Records uint32 `json:"max_records"`
	Minutes uint32 `json:"window_minutes"`
}

func (l *Limit) valid() bool {
	return l.Records >= 1 && l.Records <= mostRecords && l.Minutes >= 1 && l.Minutes <= widestWindow
}

func (l *Limit) equal(other *Limit) bool {
	return l == nil && other == nil || l != nil && other != nil && *l == *other
}

type Rule struct {
	ID         string       `json:"id" db:"id,key"`
	Key        string       `json:"key" db:"key,fixed,audit"`
	RecordType string       `json:"record_type" db:"record_type,fixed,audit"`
	Name       string       `json:"name" db:"name,audit"`
	Expression string       `json:"expression" db:"expression,audit"`
	Message    string       `json:"message" db:"message,audit"`
	Field      *string      `json:"field" db:"field_key,audit=field"`
	Timing     Timing       `json:"applies_on" db:"applies_on,audit"`
	Limit      *Limit       `json:"creation_limit"`
	Records    *uint32      `json:"-" db:"max_records"`
	Minutes    *uint32      `json:"-" db:"window_minutes"`
	Active     bool         `json:"is_active" db:"is_active,audit"`
	Position   int          `json:"position" db:"position,audit"`
	CreatedBy  *string      `json:"created_by" db:"created_by,fixed"`
	UpdatedBy  *string      `json:"updated_by" db:"updated_by"`
	CreatedAt  clock.Moment `json:"created_at" db:"created_at"`
	UpdatedAt  clock.Moment `json:"updated_at" db:"updated_at"`
}

func (r *Rule) summary() map[string]any {
	return map[string]any{"id": r.ID, "key": r.Key, "record_type": r.RecordType, "name": r.Name}
}

func (r *Rule) limit(limit *Limit) {
	r.Limit, r.Records, r.Minutes = limit, nil, nil
	if limit != nil {
		r.Records, r.Minutes = &limit.Records, &limit.Minutes
	}
}

func changesBetween(before, after *Rule) []change.Field {
	changes := rules.Changes(before, after)
	var old, current *Limit
	if before != nil {
		old = before.Limit
	}
	if after != nil {
		current = after.Limit
	}
	if !old.equal(current) {
		changes = append(changes, change.Field{Field: "creation_limit", Old: plain(old), New: plain(current)})
	}
	slices.SortFunc(changes, func(left, right change.Field) int { return strings.Compare(left.Field, right.Field) })
	return changes
}

func plain(limit *Limit) any {
	if limit == nil {
		return nil
	}
	return limit
}

func validated(ctx context.Context, kind string) (bool, error) {
	if app, err := module.From(ctx); err != nil || app.Custom(kind) {
		return err == nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return false, err
	}
	entity := registry.Find(kind)
	return entity != nil && entity.Has(subject), nil
}

func notFound() error {
	return fault.New(fault.NotFound, codeNotFound, "validation rule was not found")
}

func filled(written *string) *string {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*written)
	return &trimmed
}

func between(text string, longest int) bool {
	length := utf8.RuneCountInString(text)
	return length > 0 && length <= longest
}

func lengthProblem(longest int) string {
	return fmt.Sprintf("must have between 1 and %d characters", longest)
}

func (r *Rule) problems(check *formulas.Check) (problems fault.Problems) {
	if !between(r.Name, longestName) {
		problems.Check("name", lengthProblem(longestName))
	}
	if !between(r.Message, longestMessage) {
		problems.Check("message", lengthProblem(longestMessage))
	}
	if utf8.RuneCountInString(r.Expression) > field.LongestFormula {
		problems.Check("expression", fmt.Sprintf("must have at most %d characters", field.LongestFormula))
	} else {
		for _, problem := range check.Errors {
			problems.Check("expression", problem)
		}
	}
	if r.Limit == nil && r.Field != nil && !check.FieldExists {
		problems.Check("field", "must be an active field of the record type")
	}
	return problems
}

func (r *Rule) examine(ctx context.Context) (fault.Problems, error) {
	if r.Limit != nil {
		r.Expression, r.Field, r.Timing = "", nil, Creating
		problems := r.problems(&formulas.Check{FieldExists: true})
		if !r.Limit.valid() {
			problems.Check("creation_limit", fmt.Sprintf("max_records must be between 1 and %d and window_minutes between 1 and %d", mostRecords, widestWindow))
		}
		return problems, nil
	}
	engine, err := formulas.ProspectiveOf(ctx)
	if err != nil {
		return nil, err
	}
	check, err := engine.Check(ctx, r.RecordType, r.Expression, r.Field)
	if err != nil {
		return nil, err
	}
	return r.problems(check), nil
}

func freeKey(ctx context.Context, name string) (string, error) {
	letters := []rune(configuration.KeyFromName(name))
	base := strings.TrimRight(string(letters[:min(len(letters), longestBase)]), "_")
	taken, err := keysLike(ctx, base)
	if err != nil {
		return "", err
	}
	key := base
	for suffix := 2; slices.Contains(taken, key); suffix++ {
		key = fmt.Sprintf("%s_%d", base, suffix)
	}
	return key, nil
}

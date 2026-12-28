package scoring

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/query"
	"aphel/record"
)

type draft struct {
	Key       *string
	Label     string
	Kind      string
	Filter    any
	Signal    *string
	Points    int64
	MaxPoints *int64
	DecayDays *int64
}

func bounded(written *int64, highest int64, path string, problems *fault.Problems) *int32 {
	if written == nil {
		return nil
	}
	if *written < 1 || *written > highest {
		problems.Check(path, fmt.Sprintf("must be between 1 and %d", highest))
		return nil
	}
	return new(int32(*written))
}

type criteriaBuilder struct {
	drafts   []draft
	current  []Criterion
	keys     map[string]bool
	problems *fault.Problems
}

func buildCriteria(drafts []draft, current []Criterion, problems *fault.Problems) (built []Criterion) {
	if len(drafts) > mostCriteria {
		problems.Check("criteria", fmt.Sprintf("must have at most %d criteria", mostCriteria))
	}
	b := &criteriaBuilder{drafts, current, map[string]bool{}, problems}
	for index := range drafts {
		if criterion := b.build(index); criterion != nil {
			built = append(built, *criterion)
		}
	}
	return built
}

func (b *criteriaBuilder) build(index int) *Criterion {
	d, path := &b.drafts[index], fmt.Sprintf("criteria.%d.", index)
	criterion := &Criterion{Label: strings.TrimSpace(d.Label), Position: index}
	if length := utf8.RuneCountInString(criterion.Label); length == 0 || length > longestLabel {
		b.problems.Check(path+"label", fmt.Sprintf("must have between 1 and %d characters", longestLabel))
	}
	criterion.Key = b.key(d, criterion.Label, path)
	valid := d.Points != 0 && d.Points >= -mostPoints && d.Points <= mostPoints
	if valid {
		criterion.Points = int32(d.Points)
	} else {
		b.problems.Check(path+"points", fmt.Sprintf("must be a non-zero integer between -%d and %d", mostPoints, mostPoints))
	}
	switch criterion.Kind = Kind(strings.TrimSpace(d.Kind)); criterion.Kind {
	case profile:
		criterion.Filter = d.profile(path, b.problems)
		valid = valid && criterion.Filter != nil
	case behavior:
		d.behavior(criterion, path, b.problems)
		valid = valid && criterion.Signal != nil
	default:
		b.problems.Check(path+"kind", "must be profile or behavior")
		return nil
	}
	if !valid {
		return nil
	}
	criterion.ID = clock.NewID()
	if place := slices.IndexFunc(b.current, func(known Criterion) bool { return known.Key == criterion.Key }); place >= 0 {
		criterion.ID = b.current[place].ID
	}
	return criterion
}

func (b *criteriaBuilder) key(d *draft, label, path string) string {
	var key string
	if written := tidy(d.Key); written != nil {
		key = *written
	} else {
		key = configuration.FreeKey(label, longestBase, func(candidate string) bool {
			return b.keys[candidate] || slices.ContainsFunc(b.drafts, func(other draft) bool { return other.Key != nil && strings.TrimSpace(*other.Key) == candidate })
		})
	}
	switch {
	case !configuration.ValidKey(key):
		b.problems.Check(path+"key", configuration.KeyShape)
	case b.keys[key]:
		b.problems.Check(path+"key", "is used by another criterion of the model")
	}
	b.keys[key] = true
	return key
}

func usesScore(filter *query.Filter) bool {
	return filter.Field == scoreField || filter.Inner != nil && usesScore(filter.Inner) || slices.ContainsFunc(filter.Conditions, func(inner query.Filter) bool { return usesScore(&inner) })
}

func (d *draft) profile(path string, problems *fault.Problems) *query.Filter {
	if d.Signal != nil || d.MaxPoints != nil || d.DecayDays != nil {
		problems.Check(path+"kind", "profile criteria take only a filter and points")
	}
	if d.Filter == nil {
		problems.Check(path+"filter", "is required for profile criteria")
		return nil
	}
	filter, err := query.ParseFilter(d.Filter)
	if err != nil {
		problems.Check(path+"filter", "must be a valid filter")
		return nil
	}
	if usesScore(filter) {
		problems.Check(path+"filter", "cannot use the score field")
	}
	return filter
}

func (d *draft) behavior(criterion *Criterion, path string, problems *fault.Problems) {
	if d.Filter != nil {
		problems.Check(path+"filter", "behavior criteria do not take a filter")
	}
	if signal := tidy(d.Signal); signal != nil && slices.Contains(Signal("").Choices(), *signal) {
		criterion.Signal = new(Signal(*signal))
	} else {
		problems.Check(path+"signal", "must be one of "+strings.Join(Signal("").Choices(), ", "))
	}
	criterion.MaxPoints = bounded(d.MaxPoints, highestCap, path+"max_points", problems)
	criterion.DecayDays = bounded(d.DecayDays, mostDecayDays, path+"decay_days", problems)
}

func checkFilters(ctx context.Context, entity *record.Entity, criteria []Criterion, problems *fault.Problems) error {
	for _, criterion := range criteria {
		if criterion.Filter == nil {
			continue
		}
		found, err := query.Check(access.With(ctx, access.System()), entity, criterion.Filter, nil)
		if err != nil {
			return err
		}
		for _, problem := range found {
			rest, whole := strings.CutPrefix(problem.Field, "filter")
			if !whole {
				rest = "." + problem.Field
			}
			problems.Check(fmt.Sprintf("criteria.%d.filter%s", criterion.Position, rest), problem.Message)
		}
	}
	return nil
}

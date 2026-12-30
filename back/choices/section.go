package choices

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/payload"
	"aphel/portable"
)

type Entry struct {
	_    payload.Strict
	Key  string `json:"key"`
	Name string `json:"name"`
}

func (l *List) Entries(ctx context.Context) ([]Entry, error) {
	known, err := l.Listed(ctx, false)
	entries := make([]Entry, len(known))
	for index, choice := range known {
		entries[index] = Entry{Key: choice.Key, Name: choice.Name}
	}
	return entries, err
}

func (l *List) Check(entries []Entry, within string, issues *portable.Issues) {
	if len(entries) > l.Most {
		issues.Add(within, "too_many_"+l.Code+"s", fmt.Sprintf("a package can have at most %d %ss", l.Most, l.Label))
	}
	if within != "" {
		within += "."
	}
	keys := map[string]bool{}
	for index, entry := range entries {
		path := fmt.Sprintf("%s%d.", within, index)
		issues.Key(entry.Key, path+"key", keys)
		if length := utf8.RuneCountInString(strings.TrimSpace(entry.Name)); length == 0 || length > l.Longest {
			issues.Add(path+"name", "invalid_name", fmt.Sprintf("must have between 1 and %d characters", l.Longest))
		}
	}
}

func (l *List) Steps(ctx context.Context, section string, entries []Entry, at time.Time) ([]portable.Step, error) {
	existing, err := l.Listed(ctx, true)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]*Choice, len(existing))
	for index := range existing {
		byKey[existing[index].Key] = &existing[index]
	}
	planned := make([]portable.Step, 0, len(entries))
	position := nextPosition(existing)
	for _, entry := range entries {
		name := strings.TrimSpace(entry.Name)
		if current := byKey[entry.Key]; current != nil {
			planned = append(planned, l.renewed(section, current, name, at))
			continue
		}
		planned = append(planned, l.added(section, &Choice{clock.NewID(), entry.Key, name, true, position, clock.Moment{Time: at}, clock.Moment{Time: at}}))
		position++
	}
	return planned, nil
}

func (c *Choice) portable() configuration.Snapshot {
	return configuration.Snapshot{{Name: "name", Value: c.Name}, {Name: "active", Value: c.Active}}
}

func (l *List) added(section string, choice *Choice) portable.Step {
	item := configuration.NewItem(section, l.Event, choice.Key, choice.Name).Created(choice.portable().New())
	return portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
		run.Applied.Resolve(l.Reference, choice.Key, choice.ID)
		return l.Table.Insert(ctx, tx, choice)
	}}
}

func (l *List) renewed(section string, current *Choice, name string, at time.Time) portable.Step {
	updated := *current
	updated.Name, updated.Active, updated.UpdatedAt = name, true, clock.Moment{Time: at}
	item := configuration.NewItem(section, l.Event, updated.Key, name).Compared(configuration.Diff(current.portable(), updated.portable()))
	return portable.Step{Item: item, Write: func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		return l.Table.Update(ctx, tx, &updated)
	}}
}

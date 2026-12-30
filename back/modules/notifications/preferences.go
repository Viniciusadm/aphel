package notifications

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/notifications"
	"aphel/fault"
)

const mostUpdates = 100

type Preference struct {
	Kind    string `json:"kind"`
	Channel string `json:"channel"`
	Enabled bool   `json:"enabled"`
}

type Preferences struct {
	Preferences []Preference `json:"preferences"`
}

type choice struct {
	kind    string
	channel notifications.Channel
}

type choices map[choice]bool

func (c choices) enabled(definition *notifications.Definition, channel notifications.Channel) bool {
	if !definition.Supports(channel) {
		return false
	}
	if chosen, stored := c[choice{definition.Kind, channel}]; stored {
		return chosen
	}
	return definition.Default(channel)
}

func ownPreferences(ctx context.Context) (*Preferences, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	kinds, err := notifications.Kinds(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := findChoices(ctx, scope.UserID)
	return effective(kinds, stored), err
}

func effective(kinds []notifications.Definition, stored choices) *Preferences {
	answer := &Preferences{[]Preference{}}
	for index := range kinds {
		for _, channel := range kinds[index].Available() {
			answer.Preferences = append(answer.Preferences, Preference{kinds[index].Kind, string(channel), stored.enabled(&kinds[index], channel)})
		}
	}
	return answer
}

func updatePreferences(ctx context.Context, request Preferences) (*Preferences, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	kinds, err := notifications.Kinds(ctx)
	if err != nil {
		return nil, err
	}
	chosen, err := request.check(kinds)
	if err != nil {
		return nil, err
	}
	if len(chosen) > 0 {
		if err := saveChoices(ctx, scope.UserID, chosen); err != nil {
			return nil, err
		}
	}
	stored, err := findChoices(ctx, scope.UserID)
	return effective(kinds, stored), err
}

func (p Preferences) check(kinds []notifications.Definition) (choices, error) {
	const refused = "invalid notification preferences"
	if len(p.Preferences) > mostUpdates {
		return nil, fault.Field(refused, "preferences", fmt.Sprintf("must have at most %d items", mostUpdates))
	}
	var problems fault.Problems
	chosen := choices{}
	for index, wanted := range p.Preferences {
		path := fmt.Sprintf("preferences.%d.", index)
		at := slices.IndexFunc(kinds, func(known notifications.Definition) bool { return known.Kind == strings.TrimSpace(wanted.Kind) })
		channel := notifications.Channel(strings.TrimSpace(wanted.Channel))
		switch {
		case at < 0:
			problems.Check(path+"kind", "unknown notification kind")
		case !slices.Contains(notifications.Channels, channel):
			problems.Check(path+"channel", "must be in_app, email or push")
		case !kinds[at].Supports(channel):
			problems.Check(path+"channel", "this notification kind does not support the channel")
		default:
			chosen[choice{kinds[at].Kind, channel}] = wanted.Enabled
		}
	}
	return chosen, problems.Failure(refused)
}

func (c choices) sorted() []choice {
	return slices.SortedFunc(maps.Keys(c), func(left, right choice) int {
		return strings.Compare(left.kind+" "+string(left.channel), right.kind+" "+string(right.channel))
	})
}

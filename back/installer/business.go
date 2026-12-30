package installer

import (
	"slices"
	"strings"

	"aphel/fault"
	"aphel/module"
)

var (
	offerings = []string{"catalog_items.item", "service", "recurring"}
	teamSizes = []string{"solo", "small", "medium", "large"}
)

type Business struct {
	Type     *string  `json:"business_type"`
	Offering []string `json:"offering,default"`
	TeamSize *string  `json:"team_size"`
}

func (b *Business) tidy(app *module.App, problems *fault.Problems) *Business {
	if b == nil {
		return nil
	}
	tidied := &Business{Type: filled(b.Type), Offering: []string{}, TeamSize: filled(b.TeamSize)}
	if tidied.Type != nil && !slices.ContainsFunc(available(app), func(one *Blueprint) bool { return one.Key == *tidied.Type }) {
		problems.Check("business.business_type", "business type was not found")
	}
	for _, offered := range b.Offering {
		tidied.Offering = append(tidied.Offering, strings.TrimSpace(offered))
	}
	slices.Sort(tidied.Offering)
	tidied.Offering = slices.Compact(tidied.Offering)
	if slices.ContainsFunc(tidied.Offering, func(offered string) bool { return !slices.Contains(offerings, offered) }) {
		problems.Check("business.offering", "must contain only "+strings.Join(offerings, ", "))
	}
	if tidied.TeamSize != nil && !slices.Contains(teamSizes, *tidied.TeamSize) {
		problems.Check("business.team_size", "must be one of "+strings.Join(teamSizes, ", "))
	}
	if tidied.Type == nil && tidied.TeamSize == nil && len(tidied.Offering) == 0 {
		return nil
	}
	return tidied
}

func filled(written *string) *string {
	if written == nil {
		return nil
	}
	text := strings.TrimSpace(*written)
	if text == "" {
		return nil
	}
	return &text
}

func (b *Business) required(app *module.App) []string {
	if b == nil || b.Type == nil {
		return nil
	}
	for _, one := range available(app) {
		if one.Key == *b.Type {
			return one.Plugins.Required
		}
	}
	return nil
}

func (b *Business) blueprint() *Blueprint {
	if b == nil || b.Type == nil {
		return nil
	}
	return blueprint(*b.Type)
}

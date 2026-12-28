package bots

import (
	"encoding/json"
	"slices"
	"strings"

	"aphel/payload"
	"aphel/query"
)

type actionKind string

const (
	opensMenu     actionKind = "menu"
	sendsMessage  actionKind = "message"
	talksToAgent  actionKind = "agent"
	passesOn      actionKind = "handoff"
	usualMisses              = 2
	usualIdle                = 30
	conditionNull            = "null"
)

func (actionKind) Choices() []string {
	return []string{string(opensMenu), string(sendsMessage), string(talksToAgent), string(passesOn)}
}

type action struct {
	Type       actionKind   `json:"type"`
	Menu       string       `json:"menu,default"`
	Text       string       `json:"text,default"`
	End        bool         `json:"end,default"`
	AgentID    payload.UUID `json:"agent_id,default"`
	Goal       *string      `json:"goal"`
	OpenTicket bool         `json:"open_ticket,default"`
}

func (a *action) Defaults() { a.OpenTicket = true }

func (a *action) Missing(given func(string) bool) string {
	needed := map[actionKind]string{opensMenu: "menu", sendsMessage: "text", talksToAgent: "agent_id"}[a.Type]
	if needed != "" && !given(needed) {
		return needed
	}
	return ""
}

func (a action) MarshalJSON() ([]byte, error) {
	shown := map[string]any{"type": a.Type}
	switch a.Type {
	case opensMenu:
		shown["menu"] = a.Menu
	case sendsMessage:
		shown["text"], shown["end"] = a.Text, a.End
	case talksToAgent:
		shown["agent_id"], shown["goal"] = a.AgentID, a.Goal
	case passesOn:
		shown["open_ticket"] = a.OpenTicket
	}
	return json.Marshal(shown)
}

type option struct {
	Key         string  `json:"key"`
	Label       string  `json:"label"`
	Description *string `json:"description"`
	Action      action  `json:"action"`
}

type menu struct {
	Key     string   `json:"key"`
	Text    string   `json:"text"`
	Button  *string  `json:"button"`
	Options []option `json:"options"`
}

type profile struct {
	Key       string          `json:"key"`
	Name      string          `json:"name"`
	Condition json.RawMessage `json:"condition,default"`
	Menu      string          `json:"menu"`
}

func (p *profile) conditional() bool {
	return len(p.Condition) > 0 && string(p.Condition) != conditionNull
}

func (p *profile) filter() *query.Filter {
	if !p.conditional() {
		return nil
	}
	filter, err := query.ReadFilter(p.Condition)
	if err != nil {
		return nil
	}
	return filter
}

type definition struct {
	Greeting       *string   `json:"greeting"`
	Fallback       string    `json:"fallback"`
	HandoffMessage string    `json:"handoff_message"`
	MaxMisses      uint8     `json:"max_misses,default"`
	IdleMinutes    uint32    `json:"idle_minutes,default"`
	Keywords       []string  `json:"handoff_keywords,default"`
	Profiles       []profile `json:"profiles"`
	Menus          []menu    `json:"menus"`
}

func (d *definition) Defaults() { d.MaxMisses, d.IdleMinutes = usualMisses, usualIdle }

func (d *definition) menu(key string) *menu {
	if place := slices.IndexFunc(d.Menus, func(known menu) bool { return known.Key == key }); place >= 0 {
		return &d.Menus[place]
	}
	return nil
}

func (d definition) tidy() definition {
	if d.Greeting != nil {
		written := strings.TrimSpace(*d.Greeting)
		if d.Greeting = nil; written != "" {
			d.Greeting = &written
		}
	}
	keywords := []string{}
	for _, keyword := range d.Keywords {
		if keyword = strings.ToLower(strings.TrimSpace(keyword)); keyword != "" {
			keywords = append(keywords, keyword)
		}
	}
	d.Keywords, d.Profiles = keywords, slices.Clone(d.Profiles)
	for index := range d.Profiles {
		if !d.Profiles[index].conditional() {
			d.Profiles[index].Condition = nil
		}
	}
	return d
}

type flow struct {
	ID         string     `json:"id" db:"id,key"`
	Name       string     `json:"name" db:"name"`
	ChannelIDs []string   `json:"channel_ids" db:"channel_ids"`
	Definition definition `json:"definition" db:"definition"`
	Position   int32      `json:"position" db:"position"`
	Enabled    bool       `json:"enabled" db:"enabled"`
	Version    uint32     `json:"version" db:"version"`
}

func (f *flow) serves(channel string) bool {
	return f.Enabled && (len(f.ChannelIDs) == 0 || slices.Contains(f.ChannelIDs, channel))
}

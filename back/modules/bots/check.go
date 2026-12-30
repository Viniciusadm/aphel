package bots

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/fault"
)

const (
	longestName  = 120
	longestText  = 1_000
	longestLabel = 72
	mostOptions  = 10
	mostMisses   = 5
	leastIdle    = 5
	mostIdle     = 1_440

	badKey       = "use letters, numbers, - or _"
	agentsOff    = "turn on the AI agents module to talk with an agent"
	inactive     = "choose an active AI agent"
	repeatedName = "another bot already uses this name"
)

var keyShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func written(text string, longest int) bool {
	return strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= longest
}

type checker struct {
	fault.Problems
	agent func(id string) (problem string)
	menus map[string]bool
}

func (c *checker) require(valid bool, field, problem string) {
	if !valid {
		c.Check(field, problem)
	}
}

func (d *definition) check(agent func(id string) string) fault.Problems {
	c := &checker{agent: agent, menus: map[string]bool{}}
	for index := range d.Menus {
		c.menus[d.Menus[index].Key] = true
	}
	c.require(written(d.Fallback, longestText), "definition.fallback", "write what the bot says when it does not understand")
	c.require(written(d.HandoffMessage, longestText), "definition.handoff_message", "write what the bot says before passing to a person")
	c.require(d.Greeting == nil || utf8.RuneCountInString(*d.Greeting) <= longestText, "definition.greeting", "write at most 1000 characters")
	c.require(d.MaxMisses >= 1 && d.MaxMisses <= mostMisses, "definition.max_misses", "use a number from 1 to 5")
	c.require(d.IdleMinutes >= leastIdle && d.IdleMinutes <= mostIdle, "definition.idle_minutes", "use between 5 minutes and 24 hours")
	c.require(len(d.Menus) > 0, "definition.menus", "create at least one menu")
	c.require(len(c.menus) == len(d.Menus), "definition.menus", "two menus have the same key")
	for index := range d.Menus {
		c.menu(&d.Menus[index], "definition.menus."+strconv.Itoa(index))
	}
	c.profiles(d.Profiles)
	return c.Problems
}

func (c *checker) menu(known *menu, at string) {
	c.require(keyShape.MatchString(known.Key), at+".key", badKey)
	c.require(written(known.Text, longestText), at+".text", "write the menu message")
	c.require(len(known.Options) > 0 && len(known.Options) <= mostOptions, at+".options", "a menu has from 1 to 10 options")
	keys := map[string]bool{}
	for index := range known.Options {
		keys[known.Options[index].Key] = true
	}
	c.require(len(keys) == len(known.Options), at+".options", "two options have the same key")
	for index := range known.Options {
		one, place := &known.Options[index], at+".options."+strconv.Itoa(index)
		c.require(keyShape.MatchString(one.Key), place+".key", badKey)
		c.require(written(one.Label, longestLabel), place+".label", "write a label with up to 72 characters")
		c.action(&one.Action, place+".action")
	}
}

func (c *checker) action(chosen *action, at string) {
	switch chosen.Type {
	case opensMenu:
		c.require(c.menus[chosen.Menu], at, "choose a menu that exists")
	case sendsMessage:
		c.require(written(chosen.Text, longestText), at, "write the message to send")
	case talksToAgent:
		if problem := c.agent(string(chosen.AgentID)); problem != "" {
			c.Check(at, problem)
		}
	}
}

func (c *checker) profiles(known []profile) {
	c.require(len(known) > 0, "definition.profiles", "create at least one profile")
	keys := map[string]bool{}
	for index := range known {
		keys[known[index].Key] = true
	}
	c.require(len(keys) == len(known), "definition.profiles", "two profiles have the same key")
	for index := range known {
		one, at := &known[index], "definition.profiles."+strconv.Itoa(index)
		c.require(keyShape.MatchString(one.Key), at+".key", badKey)
		c.require(written(one.Name, longestLabel), at+".name", "write the profile name")
		c.require(c.menus[one.Menu], at+".menu", "choose the menu this profile starts with")
		c.require(!one.conditional() || one.filter() != nil, at+".condition", "the condition could not be read; build it again")
	}
}

func (d *definition) usesAgents() bool {
	for index := range d.Menus {
		for position := range d.Menus[index].Options {
			if d.Menus[index].Options[position].Action.Type == talksToAgent {
				return true
			}
		}
	}
	return false
}

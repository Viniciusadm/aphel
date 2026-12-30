package bots

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"aphel/change"
	"aphel/contracts/crm"
	"aphel/contracts/messaging"
	"aphel/payload"
)

const sampleBot = `{"greeting":"  Oi ","fallback":"?","handoff_message":"!","handoff_keywords":[" Atendente ",""],
	"profiles":[{"key":"all","name":"Todos","condition":null,"menu":"main"}],
	"menus":[{"key":"main","text":"Como posso ajudar?","options":[
		{"key":"boleto","label":"2ª via de boleto","action":{"type":"message","text":"Segue"}},
		{"key":"person","label":"Falar com alguém","action":{"type":"handoff"}}]}]}`

func sample(t *testing.T) definition {
	t.Helper()
	var read definition
	if err := payload.DecodeValues([]byte(sampleBot), &read, "bot"); err != nil {
		t.Fatal(err)
	}
	return read
}

func fieldsOf(d *definition) (found []string) {
	for _, problem := range d.check(func(string) string { return inactive }) {
		found = append(found, strings.TrimPrefix(problem.Field, "definition."))
	}
	return found
}

func TestDefinitionsHaveDefaultsAndAreTidied(t *testing.T) {
	read := sample(t)
	if read.MaxMisses != usualMisses || read.IdleMinutes != usualIdle || !read.Menus[0].Options[1].Action.OpenTicket {
		t.Errorf("%+v", read)
	}
	tidied := read.tidy()
	if *tidied.Greeting != "Oi" || !slices.Equal(tidied.Keywords, []string{"atendente"}) || tidied.Profiles[0].Condition != nil {
		t.Errorf("%+v", tidied)
	}
	if problems := fieldsOf(&tidied); problems != nil {
		t.Error(problems)
	}
}

func TestActionsAreWrittenByType(t *testing.T) {
	goal := "ajudar"
	for expected, one := range map[string]action{
		`{"menu":"a","type":"menu"}`:                      {Type: opensMenu, Menu: "a", Text: "x"},
		`{"end":true,"text":"a","type":"message"}`:        {Type: sendsMessage, Text: "a", End: true},
		`{"agent_id":"1","goal":"ajudar","type":"agent"}`: {Type: talksToAgent, AgentID: "1", Goal: &goal},
		`{"open_ticket":false,"type":"handoff"}`:          {Type: passesOn},
	} {
		if shown, err := json.Marshal(one); err != nil || string(shown) != expected {
			t.Errorf("%s, %v", shown, err)
		}
	}
}

func TestDefinitionProblems(t *testing.T) {
	for expected, alter := range map[string]func(*definition){
		"fallback":                    func(d *definition) { d.Fallback = " " },
		"handoff_message":             func(d *definition) { d.HandoffMessage = strings.Repeat("a", 1001) },
		"max_misses idle_minutes":     func(d *definition) { d.MaxMisses, d.IdleMinutes = 6, 4 },
		"menus":                       func(d *definition) { d.Menus = append(d.Menus, d.Menus[0]) },
		"menus menus.1.options":       func(d *definition) { d.Menus = append(d.Menus, menu{Key: "main", Text: "x"}) },
		"menus.0.key profiles.0.menu": func(d *definition) { d.Menus[0].Key = "a b" },
		"menus.0.options.0.action":    func(d *definition) { d.Menus[0].Options[0].Action = action{Type: opensMenu, Menu: "x"} },
		"menus.0.options.1.action":    func(d *definition) { d.Menus[0].Options[1].Action = action{Type: talksToAgent, AgentID: "1"} },
		"menus.0.options.1.label":     func(d *definition) { d.Menus[0].Options[1].Label = strings.Repeat("a", 73) },
		"profiles":                    func(d *definition) { d.Profiles = nil },
		"profiles.0.condition":        func(d *definition) { d.Profiles[0].Condition = json.RawMessage(`{"x":1}`) },
	} {
		read := sample(t)
		alter(&read)
		if found := strings.Join(fieldsOf(&read), " "); found != expected {
			t.Errorf("expected %q, found %q", expected, found)
		}
	}
}

func TestMenusFitTheChannel(t *testing.T) {
	d := sample(t)
	known, limits := &d.Menus[0], messaging.FamilyLimits(messaging.WhatsApp)
	if shown := known.message(nil); shown.body != "Como posso ajudar?\n\n1 - 2ª via de boleto\n2 - Falar com alguém" {
		t.Error(shown.body)
	}
	if shown := known.message(limits); shown.content.Type != messaging.ButtonsContent || shown.content.Options[0].ID != "boleto" {
		t.Errorf("%+v", shown)
	}
	known.Options[0].Label = "Uma opção com um texto bem comprido"
	shown := known.message(limits)
	if title := shown.content.Sections[0].Options[0].Title; shown.content.Button != usualButton || title != "Uma opção com um texto b…" {
		t.Errorf("%+v", shown)
	}
	known.Options = slices.Repeat(known.Options, 6)
	if shown := known.message(limits); shown.content.Type != messaging.TextContent {
		t.Errorf("%+v", shown)
	}
}

func TestChoices(t *testing.T) {
	d := sample(t)
	for _, sample := range []struct{ said, option, expected string }{
		{"1", "", "boleto"}, {"2.", "", "person"}, {"0", "", ""}, {"3", "", ""}, {"falar com alguem", "", "person"}, {"BOLETO", "", "boleto"},
		{"1", "person", "person"}, {"1", "outra", "boleto"}, {"não sei", "", ""},
	} {
		found := ""
		if picked := d.Menus[0].choose(sample.said, sample.option); picked != nil {
			found = picked.Key
		}
		if found != sample.expected {
			t.Errorf("%+v: %q", sample, found)
		}
	}
}

func TestKeywordsAreWholeWords(t *testing.T) {
	d := definition{Keywords: []string{"atendente", "falar com alguém", "…"}}
	for said, expected := range map[string]bool{"Quero um ATENDENTE já": true, "atendentes": false, "posso falar com alguem": true, "": false, "oi": false} {
		if d.asksPerson(said) != expected {
			t.Error(said)
		}
	}
}

func TestProfilesWithoutAPersonSkipConditions(t *testing.T) {
	condition := json.RawMessage(`{"field":"name","operator":"eq","value":"Ana"}`)
	known := &flow{Definition: definition{Profiles: []profile{{Key: "vip", Menu: "a", Condition: condition}, {Key: "all", Menu: "b"}}}}
	if chosen, first, err := known.profileOf(context.Background(), nil); chosen != "all" || first != "b" || err != nil {
		t.Error(chosen, first, err)
	}
	known.Definition.Profiles[1].Condition = condition
	if chosen, _, _ := known.profileOf(context.Background(), nil); chosen != "all" {
		t.Error(chosen)
	}
	known.Definition = definition{Menus: []menu{{Key: "m"}}}
	if chosen, first, _ := known.profileOf(context.Background(), nil); chosen != "" || first != "m" {
		t.Error(chosen, first)
	}
}

func TestSubjectsAndDescriptions(t *testing.T) {
	picked, peer := "a", "Zoe"
	lines := []messaging.TranscriptLine{
		{Inbound: true, Body: "Oi"}, {Body: "uma resposta do bot"}, {Inbound: true, Body: "uma opção do menu", OptionID: &picked}, {Inbound: true, Body: "\n Quero cancelar meu plano \nlogo"},
	}
	if subject := subjectOf(lines, "resumo", &peer); subject != "Quero cancelar meu plano" {
		t.Error(subject)
	}
	if subjectOf(lines[:3], "resumo", &peer) != "resumo" || subjectOf(lines[:3], " ", &peer) != "Zoe" || subjectOf(nil, "", nil) != unnamed {
		t.Error("wrong subject")
	}
	if text := described(lines[:2], "en"); text != "Customer: Oi\nBot: uma resposta do bot" {
		t.Error(text)
	}
	if text := described(slices.Repeat(lines[:1], 30), "pt-BR"); strings.Count(text, "Cliente: Oi") != describedLines {
		t.Error(text)
	}
}

func TestPartiesAndFirstLinks(t *testing.T) {
	company, person := change.Ref{Type: crm.Company, ID: "1"}, change.Ref{Type: crm.Contact, ID: "2"}
	if found := partyOf(&messaging.Conversation{Links: []change.Ref{{Type: "x"}, company, person}}); found == nil || *found != person {
		t.Error(found)
	}
	about := &happened{Links: []change.Ref{company, person}}
	if !about.first(&company) || about.first(&person) || about.first(nil) || !(&happened{}).first(nil) {
		t.Error("wrong first link")
	}
}

func TestPortableDefinitions(t *testing.T) {
	const agent = "01900000-0000-7000-8000-000000000001"
	d := sample(t).tidy()
	d.Menus[0].Options[0].Action = action{Type: talksToAgent, AgentID: agent}
	content, err := d.portable(map[string]string{agent: "ana"})
	if err != nil || agentActions(content)[0]["agent"] != "ana" {
		t.Fatal(content, err)
	}
	entry := &packageFlow{Definition: content}
	back, err := entry.read(func(key string) (string, error) { return agent, nil })
	if err != nil || back.Menus[0].Options[0].Action.AgentID != agent {
		t.Error(back, err)
	}
	normal, err := entry.normal()
	if err != nil || agentActions(normal)[0]["agent"] != "ana" || agentActions(content)[0]["agent"] != "ana" {
		t.Error(normal, err)
	}
	delete(agentActions(content)[0], "agent")
	if _, err := entry.normal(); err == nil {
		t.Error("an agent without key was accepted")
	}
}

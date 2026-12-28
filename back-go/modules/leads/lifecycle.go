package leads

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/clock"
	contract "aphel/contracts/leads"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/field"
	"aphel/payload"
	"aphel/record"
)

const (
	stageField = contract.LifecycleStageField

	leadStage        = contract.LeadStage
	qualifiedStage   = "qualified"
	opportunityStage = "opportunity"
	customerStage    = "customer"
	formerStage      = "former_customer"

	longestStage = 64

	notActive = "must be one of the active lifecycle stages"
)

var stages = record.Field{
	Key: stageField, Labels: field.Localized("Lifecycle stage", "Estágio do ciclo de vida"), Type: field.Select,
	Options: []field.Choice{
		{Value: leadStage, Labels: field.Localized("Lead", "Lead"), Color: "#64748b"},
		{Value: qualifiedStage, Labels: field.Localized("Qualified", "Qualificado"), Color: "#0ea5e9"},
		{Value: opportunityStage, Labels: field.Localized("Opportunity", "Oportunidade"), Color: "#8b5cf6"},
		{Value: customerStage, Labels: field.Localized("Customer", "Cliente"), Color: "#22c55e"},
		{Value: formerStage, Labels: field.Localized("Former customer", "Ex-cliente"), Color: "#f97316"},
	},
}

var sideTables = map[string]string{people.Record: "leads_contact_extension", organizations.Record: "leads_company_extension"}

func extended(kind string) record.Addition {
	return record.Addition{Type: kind, SideTable: &record.Extension{Table: sideTables[kind], RecordColumn: "record_id"}, Fields: []record.Field{stages}}
}

type Trigger string

const (
	dealCreated  Trigger = "deal_created"
	dealWon      Trigger = "deal_won"
	allDealsLost Trigger = "all_deals_lost"

	triggerProblem = "must be deal_created, deal_won or all_deals_lost"
)

type Rule struct {
	Trigger   Trigger  `json:"trigger"`
	Enabled   bool     `json:"enabled"`
	Target    string   `json:"target_stage"`
	From      []string `json:"from_stages"`
	FromEmpty bool     `json:"from_empty"`
}

func usualRules() []Rule {
	return []Rule{
		{dealCreated, true, opportunityStage, []string{leadStage, qualifiedStage, formerStage}, true},
		{dealWon, true, customerStage, []string{leadStage, qualifiedStage, opportunityStage, formerStage}, true},
		{allDealsLost, true, qualifiedStage, []string{opportunityStage}, false},
	}
}

func (r *Rule) appliesFrom(current *string) bool {
	if current == nil {
		return r.FromEmpty
	}
	return *current != r.Target && slices.Contains(r.From, *current)
}

type Settings struct {
	Rules        []Rule
	Disqualified *string
	UpdatedAt    *clock.Moment
}

func (s *Settings) rule(trigger Trigger) *Rule {
	for index := range s.Rules {
		if s.Rules[index].Trigger == trigger {
			return &s.Rules[index]
		}
	}
	return nil
}

func (s *Settings) copied() *Settings {
	copied := *s
	copied.Rules = slices.Clone(s.Rules)
	return &copied
}

func (s *Settings) snapshot() map[string]any {
	return map[string]any{"rules": s.Rules, "disqualified_stage": s.Disqualified}
}

type storedRule struct {
	Trigger   Trigger   `json:"trigger"`
	Enabled   *bool     `json:"enabled"`
	Target    *string   `json:"target_stage"`
	From      *[]string `json:"from_stages"`
	FromEmpty *bool     `json:"from_empty"`
}

func (r *storedRule) over(rule *Rule) {
	set(&rule.Enabled, r.Enabled)
	set(&rule.Target, r.Target)
	set(&rule.From, r.From)
	set(&rule.FromEmpty, r.FromEmpty)
}

func set[T any](target, written *T) {
	if written != nil {
		*target = *written
	}
}

func settingsFrom(stored []storedRule) *Settings {
	settings := &Settings{Rules: usualRules()}
	for index := range slices.Backward(stored) {
		if rule := settings.rule(stored[index].Trigger); rule != nil {
			stored[index].over(rule)
		}
	}
	return settings
}

type stageOptions []field.Option

func (o stageOptions) find(value string) *field.Option {
	for index := range o {
		if o[index].Value == value {
			return &o[index]
		}
	}
	return nil
}

func (o stageOptions) active(value string) bool {
	found := o.find(value)
	return found != nil && found.Active
}

type ruleInput struct {
	_         payload.Strict
	Trigger   string    `json:"trigger"`
	Enabled   *bool     `json:"enabled"`
	Target    *string   `json:"target_stage"`
	From      *[]string `json:"from_stages"`
	FromEmpty *bool     `json:"from_empty"`
}

type settingsRequest struct {
	_            payload.Strict
	Rules        []ruleInput              `json:"rules,default"`
	Disqualified payload.Optional[string] `json:"disqualified_stage"`
}

func (r *settingsRequest) over(current *Settings, options stageOptions) (*Settings, error) {
	var problems fault.Problems
	next, seen := current.copied(), map[Trigger]bool{}
	for index := range r.Rules {
		input, path := &r.Rules[index], fmt.Sprintf("rules.%d.", index)
		trigger := Trigger(strings.TrimSpace(input.Trigger))
		rule := next.rule(trigger)
		switch {
		case rule == nil:
			problems.Check(path+"trigger", triggerProblem)
			continue
		case seen[trigger]:
			problems.Check(path+"trigger", "is repeated")
			continue
		}
		seen[trigger] = true
		input.change(rule, options, path, &problems)
	}
	if r.Disqualified.Set {
		next.Disqualified = trimmed(r.Disqualified.Value)
		if next.Disqualified != nil && !options.active(*next.Disqualified) {
			problems.Check("disqualified_stage", notActive)
		}
	}
	return next, problems.Failure("invalid lifecycle settings")
}

func (i *ruleInput) change(rule *Rule, options stageOptions, path string, problems *fault.Problems) {
	set(&rule.Enabled, i.Enabled)
	set(&rule.FromEmpty, i.FromEmpty)
	if i.Target != nil {
		rule.Target = strings.TrimSpace(*i.Target)
		if !options.active(rule.Target) {
			problems.Check(path+"target_stage", notActive)
		}
	}
	if i.From == nil {
		return
	}
	rule.From = []string{}
	for _, written := range *i.From {
		stage := strings.TrimSpace(written)
		if !validStage(stage) || options.find(stage) == nil {
			problems.Check(path+"from_stages", "must list lifecycle stages of the field")
			return
		}
		if !slices.Contains(rule.From, stage) {
			rule.From = append(rule.From, stage)
		}
	}
}

func validStage(stage string) bool {
	length := utf8.RuneCountInString(strings.TrimSpace(stage))
	return length > 0 && length <= longestStage
}

func trimmed(written *string) *string {
	if written == nil {
		return nil
	}
	text := strings.TrimSpace(*written)
	if text == "" {
		return nil
	}
	return &text
}

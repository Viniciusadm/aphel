package automations

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/contracts/automation"
	"aphel/contracts/configuration"
	"aphel/modules/automations/flow"
	"aphel/payload"
	"aphel/portable"
	"aphel/record"
)

func (portableAutomations) Validate(ctx context.Context, whole *configuration.Package, content any) ([]configuration.Issue, error) {
	declared, issue := configuration.ParseSection[[]portableAutomation](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	var issues portable.Issues
	if len(declared) > mostAutomations {
		issues.Add("", codeTooMany, fmt.Sprintf("a package can have at most %d automations", mostAutomations))
	}
	index, err := loadIndex(ctx)
	if err != nil {
		return nil, err
	}
	checking := checker{}
	if checking.known, err = availableIn(ctx, whole, index); err != nil {
		return nil, err
	}
	if checking.registry, err = portable.Registry(ctx, whole); err != nil {
		return nil, err
	}
	if checking.actions, err = automation.Actions(ctx); err != nil {
		return nil, err
	}
	if checking.triggers, err = automation.Triggers(ctx); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for at := range declared {
		path := strconv.Itoa(at)
		switch key := declared[at].Key; {
		case !validKey.MatchString(key):
			issues = append(issues, configuration.Issue{Path: path + ".key", Code: configuration.CodeInvalidKey, Message: invalidKey})
		case seen[key]:
			issues = append(issues, configuration.Issue{Path: path + ".key", Code: configuration.CodeDuplicatedKey, Message: "is declared more than once"})
		default:
			seen[key] = true
		}
		issues = append(issues, configuration.Under(path, checking.check(&declared[at]))...)
	}
	stored, err := allAutomations(ctx)
	if err != nil {
		return nil, err
	}
	total := len(stored)
	for at := range declared {
		if !slices.ContainsFunc(stored, func(known Automation) bool { return known.Key == declared[at].Key }) {
			total++
		}
	}
	if total > mostAutomations {
		issues.Add("", codeTooMany, fmt.Sprintf("the organization would have more than %d automations", mostAutomations))
	}
	return issues, nil
}

type checker struct {
	registry *record.Registry
	known    available
	actions  []*automation.Action
	triggers []*automation.Trigger
}

func (c *checker) check(entry *portableAutomation) (issues portable.Issues) {
	if length := utf8.RuneCountInString(strings.TrimSpace(entry.Name)); length == 0 || length > longestName {
		issues.Add("name", "invalid_name", fmt.Sprintf("must have between 1 and %d characters", longestName))
	}
	if entry.Description != nil && utf8.RuneCountInString(strings.TrimSpace(*entry.Description)) > longestDescription {
		issues.Add("description", "invalid_description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
	entity := c.registry.Find(entry.RecordType)
	if !automation.Automatable(entity) {
		entity = nil
		issues.Add("record_type", "unknown_record_type", "must be a record type that supports automations or a custom object of the package or the organization")
	}
	c.trigger(entry, entity, &issues)
	c.known.checkSegments(entry.Definition, "definition", &issues)
	c.definition(entry, entity, &issues)
	return issues
}

func (c *checker) trigger(entry *portableAutomation, entity *record.Entity, issues *portable.Issues) {
	parsed, err := automation.ParseTrigger(entry.Trigger)
	if err != nil {
		issues.Add("trigger", "invalid_trigger", "is invalid: "+err.Error())
		return
	}
	at := slices.IndexFunc(c.triggers, func(known *automation.Trigger) bool { return known.Key == parsed.Type })
	if at < 0 {
		issues.Add("trigger.type", "unknown_trigger", parsed.Type+" is not a known trigger")
	} else if entity != nil && !supported(c.triggers[at].Supports, entity) {
		issues.Add("trigger.type", "unsupported_trigger", parsed.Type+" is not available for "+entry.RecordType)
	}
	if written, ok := entry.Trigger.(map[string]any); ok {
		c.known.check(written, "trigger", triggerLinks, issues)
	}
	c.known.checkSegments(entry.Trigger, "trigger", issues)
}

func (c *checker) definition(entry *portableAutomation, entity *record.Entity, issues *portable.Issues) {
	written, err := payload.Encode(entry.Definition)
	if err != nil || len(written) > flow.LargestSize {
		issues.Add("definition", "definition_too_large", fmt.Sprintf("must have at most %d bytes", flow.LargestSize))
		return
	}
	parsed, err := flow.Parse(entry.Definition)
	if err != nil {
		issues.Add("definition", codeBroken, "is invalid: "+err.Error())
		return
	}
	for _, problem := range parsed.StructureProblems() {
		issues.Add(problem.Field, codeBroken, problem.Message)
	}
	for index := range parsed.Steps {
		step, path := &parsed.Steps[index], flow.StepPath(index)
		if step.Kind != flow.Action {
			continue
		}
		action := actionOf(c.actions, step)
		if action == nil {
			issues.Add(path+".action", "unknown_action", step.Action+" is not a known action")
		} else {
			if entity != nil && !supported(action.Supports, entity) {
				issues.Add(path+".action", "unsupported_action", step.Action+" is not available for "+entry.RecordType)
			}
			for _, name := range action.Secrets {
				for _, property := range []string{name, configuredFlag(name)} {
					if _, given := step.Settings()[property]; given {
						issues.Add(path+".config."+property, "secret_not_portable", "secrets are never part of a package; configure it after installing")
					}
				}
			}
		}
		c.known.check(step.Settings(), path+".config", actionLinks, issues)
	}
}

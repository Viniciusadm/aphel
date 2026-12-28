package forms

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/assignment"
	"aphel/contracts/crm"
	"aphel/contracts/people"
	"aphel/contracts/tagging"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/native"
)

const (
	mostFields       = 30
	mostOptions      = 50
	mostOrigins      = 20
	longestName      = 120
	longestLabel     = 120
	longestOption    = 100
	longestHint      = 120
	longestTemplate  = 200
	longestMessage   = 500
	longestURL       = 500
	longestSource    = 120
	longestSubmit    = 60
	longestAmount    = 16
	unnamedContact   = "map a required field to the contact first name or full name"
	inactiveActor    = "the acting user is not an active member of the organization"
	checkboxMismatch = "checkbox fields can only be mapped to checkbox contact fields"
)

var (
	mappable     = []string{"text", "long_text", "email", "phone", "url", "select", "checkbox", "number", "currency", "date"}
	unmappable   = []string{"owner_id", "company_id", "created_at", "updated_at"}
	fieldKey     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	originShape  = regexp.MustCompile(`^https?://[a-z0-9.\-:\[\]]+$`)
	amountShape  = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,2})?$`)
	addressShape = regexp.MustCompile(`^https?://[^/]`)
)

type target struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Type   string `json:"field_type"`
	Custom bool   `json:"custom"`
}

func contactFields(ctx context.Context) ([]target, error) {
	entity, err := native.EntityOf(ctx, people.Record)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	var found []target
	for index := range set.Fields {
		if known := &set.Fields[index]; known.Usable() {
			found = append(found, target{known.Key, known.Label, known.TypeName(), known.Custom()})
		}
	}
	return found, nil
}

func targetFields(ctx context.Context) ([]target, error) {
	found, err := contactFields(ctx)
	return append([]target{}, slices.DeleteFunc(found, func(known target) bool {
		return !slices.Contains(mappable, known.Type) || slices.Contains(unmappable, known.Key)
	})...), err
}

type pipelineOption struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Default bool           `json:"is_default"`
	Stages  []workflow.Ref `json:"stages"`
}

func pipelines(ctx context.Context) ([]pipelineOption, error) {
	options := []pipelineOption{}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return options, err
	}
	found, err := catalog.Views(ctx, crm.Deal)
	for _, view := range found {
		if !view.Active {
			continue
		}
		shown := pipelineOption{ID: view.ID, Name: view.Name, Default: view.IsDefault, Stages: []workflow.Ref{}}
		for _, stage := range view.Stages {
			if stage.Active {
				shown.Stages = append(shown.Stages, stage.Ref())
			}
		}
		options = append(options, shown)
	}
	return options, err
}

func trimmed(written *string) *string {
	if written == nil {
		return nil
	}
	if text := strings.TrimSpace(*written); text != "" {
		return &text
	}
	return nil
}

func textOr(written *string, otherwise string) string {
	if written == nil {
		return otherwise
	}
	return *written
}

func longer(written *string, most int) bool {
	return written != nil && utf8.RuneCountInString(*written) > most
}

func missingOrLonger(written string, most int) bool {
	return written == "" || utf8.RuneCountInString(written) > most
}

func webAddress(written string) bool {
	return addressShape.MatchString(written) && !strings.ContainsFunc(written, func(letter rune) bool {
		return unicode.IsSpace(letter) || unicode.IsControl(letter) || strings.ContainsRune(`"<>`, letter)
	})
}

func originOf(written string) (string, bool) {
	written = strings.ToLower(strings.TrimRight(strings.TrimSpace(written), "/"))
	return written, originShape.MatchString(written)
}

type checking struct {
	ctx      context.Context
	problems fault.Problems
	targets  []target
	keys     []string
	mapped   []string
}

func (c *checking) field(index int, written *formField) formField {
	at := func(name string) string { return fmt.Sprintf("fields.%d.%s", index, name) }
	tidied := formField{
		Key: strings.TrimSpace(written.Key), Label: strings.TrimSpace(written.Label), Kind: written.Kind, Required: written.Required,
		Placeholder: trimmed(written.Placeholder), Options: []option{}, Target: trimmed(written.Target),
	}
	switch {
	case !fieldKey.MatchString(tidied.Key):
		c.problems.Check(at("key"), "must be lowercase letters, digits or underscores starting with a letter (up to 40)")
	case slices.Contains(c.keys, tidied.Key):
		c.problems.Check(at("key"), "is duplicated")
	}
	c.keys = append(c.keys, tidied.Key)
	if missingOrLonger(tidied.Label, longestLabel) {
		c.problems.Check(at("label"), "is required and must have at most 120 characters")
	}
	if longer(tidied.Placeholder, longestHint) {
		c.problems.Check(at("placeholder"), "must have at most 120 characters")
	}
	if tidied.Kind == selectField {
		tidied.Options = c.options(at("options"), written.Options)
	}
	if tidied.Target != nil {
		c.target(at, &tidied)
	}
	return tidied
}

func (c *checking) options(path string, written []option) []option {
	if len(written) == 0 || len(written) > mostOptions {
		c.problems.Check(path, "a select needs between 1 and 50 options")
	}
	options := []option{}
	var known []string
	for index, item := range written {
		value, label := strings.TrimSpace(item.Value), strings.TrimSpace(item.Label)
		place := fmt.Sprintf("%s.%d", path, index)
		switch {
		case missingOrLonger(value, longestOption) || missingOrLonger(label, longestOption):
			c.problems.Check(place, "value and label are required (up to 100 characters)")
		case slices.Contains(known, value):
			c.problems.Check(place+".value", "is duplicated")
		default:
			known = append(known, value)
		}
		options = append(options, option{value, label})
	}
	return options
}

func (c *checking) target(at func(string) string, written *formField) {
	place := slices.IndexFunc(c.targets, func(known target) bool { return known.Key == *written.Target })
	if place < 0 {
		c.problems.Check(at("target"), "is not a writable contact field")
		return
	}
	if (c.targets[place].Type == string(checkboxField)) != (written.Kind == checkboxField) {
		c.problems.Check(at("target"), checkboxMismatch)
	}
	if slices.Contains(c.mapped, *written.Target) {
		c.problems.Check(at("target"), "this contact field is already mapped")
	}
	c.mapped = append(c.mapped, *written.Target)
	if (*written.Target == "first_name" || *written.Target == fullName) && !written.Required {
		c.problems.Check(at("required"), "the field mapped to the contact name must be required")
	}
}

func (c *checking) deal(actor context.Context, written *formDeal) *formDeal {
	tidied := *written
	tidied.Title, tidied.Amount = strings.TrimSpace(written.Title), trimmed(written.Amount)
	if missingOrLonger(tidied.Title, longestTemplate) {
		c.problems.Check("deal.title_template", "is required and must have at most 200 characters")
	}
	if tidied.Amount != nil {
		tidied.Amount = new(strings.ReplaceAll(*tidied.Amount, ",", "."))
		if !amountShape.MatchString(*tidied.Amount) {
			c.problems.Check("deal.amount", "must be a decimal number with up to 2 decimal places")
		}
	}
	known, _ := pipelines(actor)
	place := slices.IndexFunc(known, func(option pipelineOption) bool { return option.ID == written.PipelineID })
	if place < 0 {
		c.problems.Check("deal.pipeline_id", "is not an active pipeline visible to the acting user")
	} else if !slices.ContainsFunc(known[place].Stages, func(stage workflow.Ref) bool { return stage.ID == written.StageID }) {
		c.problems.Check("deal.stage_id", "is not an active stage of the pipeline")
	}
	return &tidied
}

func scopeOf(ctx context.Context, user string) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	return app.LoadScope(ctx, user)
}

func (c *checking) actor(user string, withDeal bool) (context.Context, error) {
	scope, err := scopeOf(c.ctx, user)
	if err != nil {
		return nil, err
	}
	if scope == nil {
		c.problems.Check("acting_user_id", inactiveActor)
		return nil, nil
	}
	if !scope.Has(crm.CreateContacts) {
		c.problems.Check("acting_user_id", "the acting user cannot create people")
	}
	if withDeal && !scope.Has(crm.CreateDeals) {
		c.problems.Check("acting_user_id", "the acting user cannot create deals")
	}
	return access.With(c.ctx, scope), nil
}

func (c *checking) people(actor context.Context, tidied *definition) error {
	if tidied.TagID != nil && actor != nil {
		_, valid := clock.ParseID(*tidied.TagID)
		if valid {
			_, err := tagging.Get.Call(actor, tagging.GetTag{ID: *tidied.TagID})
			valid = err == nil
		}
		if !valid {
			c.problems.Check("tag_id", "tag not found")
		}
	}
	if tidied.OwnerID != nil {
		owner, err := scopeOf(c.ctx, string(*tidied.OwnerID))
		if err != nil {
			return err
		}
		if owner == nil {
			c.problems.Check("owner_id", "the owner is not an active member of the organization")
		}
	}
	if tidied.Rule == nil {
		return nil
	}
	selector, err := assignment.SelectorOf(c.ctx)
	if err != nil {
		return err
	}
	usable := false
	if selector != nil {
		if usable, err = selector.Usable(c.ctx, *tidied.Rule, people.Record); err != nil {
			return err
		}
	}
	if !usable {
		c.problems.Check("distribution_rule_id", "must be an active lead distribution rule for people")
	}
	return nil
}

func (c *checking) texts(written, tidied *definition) {
	if longer(tidied.Source, longestSource) {
		c.problems.Check("source", "must have at most 120 characters")
	}
	if longer(tidied.SuccessMessage, longestMessage) {
		c.problems.Check("success_message", "must have at most 500 characters")
	}
	if longer(tidied.SubmitLabel, longestSubmit) {
		c.problems.Check("submit_label", "must have at most 60 characters")
	}
	if tidied.RedirectURL != nil && (longer(tidied.RedirectURL, longestURL) || !webAddress(*tidied.RedirectURL)) {
		c.problems.Check("redirect_url", "must be an http(s) URL with at most 500 characters")
	}
	if len(written.Origins) > mostOrigins {
		c.problems.Check("allowed_origins", "at most 20 origins")
	}
	for index, item := range written.Origins {
		origin, valid := originOf(item)
		if !valid {
			c.problems.Check(fmt.Sprintf("allowed_origins.%d", index), "must look like https://www.example.com (scheme and host, no path)")
		} else if !slices.Contains(tidied.Origins, origin) {
			tidied.Origins = append(tidied.Origins, origin)
		}
	}
	tidied.Appearance.check(&c.problems)
}

func checked(ctx context.Context, request *formRequest, creator string) (*form, error) {
	c := &checking{ctx: ctx}
	accepted := &form{Name: strings.TrimSpace(request.Name), Active: request.Active}
	if missingOrLonger(accepted.Name, longestName) {
		c.problems.Check("name", "is required and must have at most 120 characters")
	}
	if request.ActingUser != nil {
		creator = string(*request.ActingUser)
		accepted.ActingUser = &creator
	}
	written := &request.definition
	actor, err := c.actor(creator, written.Deal != nil)
	if err != nil {
		return nil, err
	}
	if c.targets, err = targetFields(ctx); err != nil {
		return nil, err
	}
	if len(written.Fields) == 0 || len(written.Fields) > mostFields {
		c.problems.Check("fields", "a form needs between 1 and 30 fields")
	}
	tidied := definition{
		Fields: []formField{}, Deal: written.Deal, TagID: trimmed(written.TagID), OwnerID: written.OwnerID, Rule: trimmed(written.Rule), Source: trimmed(written.Source),
		SuccessMessage: trimmed(written.SuccessMessage), RedirectURL: trimmed(written.RedirectURL), Origins: []string{}, Dedupe: written.Dedupe,
		SubmitLabel: trimmed(written.SubmitLabel), Appearance: written.Appearance.tidy(),
	}
	for index := range written.Fields {
		tidied.Fields = append(tidied.Fields, c.field(index, &written.Fields[index]))
	}
	if !slices.Contains(c.mapped, "first_name") && !slices.Contains(c.mapped, fullName) {
		c.problems.Check("fields", unnamedContact)
	}
	if written.Deal != nil && actor != nil {
		tidied.Deal = c.deal(actor, written.Deal)
	}
	if err := c.people(actor, &tidied); err != nil {
		return nil, err
	}
	c.texts(written, &tidied)
	accepted.Definition = tidied
	return accepted, coded(codeInvalid, "invalid lead form", c.problems)
}

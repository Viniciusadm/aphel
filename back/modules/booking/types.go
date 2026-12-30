package booking

import (
	"context"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/assignment"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
)

type questionRequest struct {
	_            payload.Strict
	Key          *string       `json:"key"`
	Label        string        `json:"label"`
	Kind         *questionKind `json:"kind"`
	Required     bool          `json:"required,default"`
	ContactField *string       `json:"contact_field"`
}

type typeRequest struct {
	_         payload.Strict
	Name      *string                  `json:"name"`
	Slug      *string                  `json:"slug"`
	About     payload.Optional[string] `json:"description"`
	Duration  *uint32                  `json:"duration_minutes"`
	Interval  *uint32                  `json:"slot_interval_minutes"`
	Location  *locationKind            `json:"location_kind"`
	Place     payload.Optional[string] `json:"location_value"`
	Questions *[]questionRequest       `json:"questions"`
	Protected *bool                    `json:"spam_protection"`
	RuleID    payload.Optional[string] `json:"distribution_rule_id"`
	Active    *bool                    `json:"is_active"`
}

type reference struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type typeView struct {
	ID        string       `json:"id"`
	Slug      string       `json:"slug"`
	Name      string       `json:"name"`
	About     *string      `json:"description"`
	Duration  uint32       `json:"duration_minutes"`
	Interval  uint32       `json:"slot_interval_minutes"`
	Location  locationKind `json:"location_kind"`
	Place     *string      `json:"location_value"`
	Questions []question   `json:"questions"`
	Protected bool         `json:"spam_protection"`
	Kind      string       `json:"kind"`
	Owner     reference    `json:"owner"`
	Rule      *reference   `json:"distribution_rule"`
	Active    bool         `json:"is_active"`
	Path      string       `json:"booking_path"`
	CreatedAt clock.Moment `json:"created_at"`
	UpdatedAt clock.Moment `json:"updated_at"`
}

func (t *meetingType) view() *typeView {
	shown := &typeView{
		ID: t.ID, Slug: t.Slug, Name: t.Name, About: t.About, Duration: t.Duration, Interval: t.Interval, Location: t.Location, Place: t.Place,
		Questions: t.Questions, Protected: t.Protected, Kind: "personal", Owner: reference{t.OwnerID, t.owner}, Active: t.Active, Path: "/book/" + t.Slug,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
	if t.RuleID != nil {
		shown.Kind, shown.Rule = "team", &reference{*t.RuleID, t.ruleLabel}
	}
	return shown
}

func views(ctx context.Context, types ...meetingType) ([]*typeView, error) {
	var ids []string
	for index := range types {
		if rule := types[index].RuleID; rule != nil {
			ids = append(ids, *rule)
		}
	}
	names := map[string]string{}
	if len(ids) > 0 {
		hosts, found, err := module.Provider[assignment.Hosts](ctx)
		if err == nil && found {
			names, err = hosts.RuleNames(ctx, ids)
		}
		if err != nil {
			return nil, err
		}
	}
	shown := make([]*typeView, len(types))
	for index := range types {
		if rule := types[index].RuleID; rule != nil {
			types[index].ruleLabel = names[*rule]
		}
		shown[index] = types[index].view()
	}
	return shown, nil
}

func typePage(ctx context.Context, page httpapi.Page) ([]*typeView, int, error) {
	visible, err := visibility(ctx)
	if err != nil {
		return nil, 0, err
	}
	found, total, err := listTypes(ctx, visible, page.Size, page.Offset())
	if err != nil {
		return nil, 0, err
	}
	shown, err := views(ctx, found...)
	return shown, total, err
}

func visibleType(ctx context.Context, written string) (*meetingType, error) {
	visible, err := visibility(ctx)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, typeNotFound()
	}
	found, err := findType(ctx, "id", id, visible)
	if err == nil && found == nil {
		err = typeNotFound()
	}
	return found, err
}

func one(ctx context.Context, known *meetingType) (*typeView, error) {
	shown, err := views(ctx, *known)
	if err != nil {
		return nil, err
	}
	return shown[0], nil
}

func getType(ctx context.Context, id string) (*typeView, error) {
	found, err := visibleType(ctx, id)
	if err != nil {
		return nil, err
	}
	return one(ctx, found)
}

func requireTeam(ctx context.Context) error {
	visible, err := visibility(ctx)
	if err == nil && visible.Reach < access.Team {
		return fault.New(fault.Forbidden, access.CodePermissionDenied, "team booking links need booking.manage for the team or the organization")
	}
	return err
}

func activeRules(ctx context.Context) ([]reference, error) {
	if err := requireTeam(ctx); err != nil {
		return nil, err
	}
	listed := []reference{}
	hosts, found, err := module.Provider[assignment.Hosts](ctx)
	if err != nil || !found {
		return listed, err
	}
	rules, err := hosts.ActiveRules(ctx)
	for _, rule := range rules {
		listed = append(listed, reference{rule.ID, rule.Name})
	}
	return listed, err
}

func (c *checking) rule(ctx context.Context, written string) (*assignment.HostRule, error) {
	if err := requireTeam(ctx); err != nil {
		return nil, err
	}
	const field = "distribution_rule_id"
	id, valid := clock.ParseID(written)
	hosts, enabled, err := module.Provider[assignment.Hosts](ctx)
	if err != nil {
		return nil, err
	}
	if !valid || !enabled {
		c.Check(field, "distribution rule was not found")
		return nil, nil
	}
	rule, err := hosts.FindRule(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case rule == nil:
		c.Check(field, "distribution rule was not found")
	case !rule.Active:
		c.Check(field, "distribution rule is inactive")
	default:
		return rule, nil
	}
	return nil, nil
}

func (r *typeRequest) options(ctx context.Context) ([]contactField, error) {
	for _, written := range *r.Questions {
		if written.ContactField != nil {
			return contactFields(ctx)
		}
	}
	return nil, nil
}

func (c *checking) naming(r *typeRequest, known *meetingType) {
	if r.Name != nil {
		known.Name, _ = c.text("name", *r.Name, longestName)
	}
	if r.Slug != nil {
		known.Slug = c.slug(*r.Slug)
	}
}

func (c *checking) details(r *typeRequest, known *meetingType) {
	if r.About.Set {
		known.About = c.optional("description", r.About.Value, longestAbout)
	}
	if r.Duration != nil {
		known.Duration = c.between("duration_minutes", *r.Duration, leastDuration, mostDuration)
	}
	if r.Interval != nil {
		known.Interval = c.between("slot_interval_minutes", *r.Interval, leastDuration, mostInterval)
	}
	if r.Location != nil {
		known.Location = *r.Location
	}
	if r.Place.Set {
		known.Place = c.optional("location_value", r.Place.Value, longestPlace)
	}
	if r.Protected != nil {
		known.Protected = *r.Protected
	}
	if r.Active != nil {
		known.Active = *r.Active
	}
}

func (c *checking) linked(ctx context.Context, r *typeRequest, known *meetingType) error {
	if r.Questions != nil {
		options, err := r.options(ctx)
		if err != nil {
			return err
		}
		known.Questions = c.questions(*r.Questions, options)
	}
	if r.RuleID.Set {
		known.RuleID = nil
		if r.RuleID.Value != nil {
			rule, err := c.rule(ctx, *r.RuleID.Value)
			if err != nil {
				return err
			}
			if rule != nil {
				known.RuleID, known.ruleLabel = &rule.ID, rule.Name
			}
		}
	}
	return nil
}

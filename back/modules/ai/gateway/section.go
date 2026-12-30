package gateway

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/tenant"
	"aphel/text"
)

const (
	sectionKey       = "ai"
	profileItem      = "ai_profile"
	routingItem      = "ai_routing"
	routingKey       = "routing"
	codeNeedsProfile = "ai_routing_needs_profile"
)

type packageModel struct {
	_            payload.Strict
	Model        string   `json:"model"`
	Label        *string  `json:"label,omitempty"`
	Capabilities []string `json:"capabilities"`
	InputPrice   *Price   `json:"input_price,omitempty"`
	OutputPrice  *Price   `json:"output_price,omitempty"`
	AudioPrice   *Price   `json:"audio_minute_price,omitempty"`
}

type packageProfile struct {
	_        payload.Strict
	Key      string         `json:"key"`
	Name     string         `json:"name"`
	Protocol string         `json:"protocol"`
	Address  *string        `json:"base_url,omitempty"`
	Active   bool           `json:"is_active,default"`
	Models   []packageModel `json:"models"`
}

func (p *packageProfile) Defaults() { p.Active = true }

type modelRef struct {
	_       payload.Strict
	Profile string `json:"profile"`
	Model   string `json:"model"`
}

type packageRoute struct {
	_       payload.Strict
	Target  string     `json:"target"`
	Models  []modelRef `json:"models"`
	Enabled bool       `json:"enabled,default"`
}

func (r *packageRoute) Defaults() { r.Enabled = true }

type packageAI struct {
	_        payload.Strict
	Profiles []packageProfile `json:"profiles,default"`
	Routes   *[]packageRoute  `json:"routes,omitempty"`
}

type Section struct{}

func (Section) Key() string { return sectionKey }

func (Section) Order() int { return 40 }

type keyedProfiles struct {
	profiles []Profile
	keys     map[string]string
}

func (k *keyedProfiles) find(key string) *Profile {
	for index := range k.profiles {
		if k.keys[k.profiles[index].ID] == key {
			return &k.profiles[index]
		}
	}
	return nil
}

func (k *keyedProfiles) put(key string, profile Profile) {
	if known := k.find(key); known != nil {
		*known = profile
		return
	}
	k.profiles = append(k.profiles, profile)
	k.keys[profile.ID] = key
}

func (k *keyedProfiles) clone() *keyedProfiles {
	keys := make(map[string]string, len(k.keys))
	for id, key := range k.keys {
		keys[id] = key
	}
	return &keyedProfiles{slices.Clone(k.profiles), keys}
}

func readKeyed(ctx context.Context) (*keyedProfiles, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := storedProfiles(ctx, db)
	if err != nil {
		return nil, err
	}
	service, err := configuration.KeysOf(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := service.Keys(ctx, profileKind)
	if err != nil {
		return nil, err
	}
	named := make([]configuration.Named, len(profiles))
	for index := range profiles {
		named[index] = configuration.Named{ID: profiles[index].ID, Name: profiles[index].Name}
	}
	found := &keyedProfiles{profiles, map[string]string{}}
	for _, keyed := range configuration.AssignKeys(named, stored) {
		found.keys[keyed.ID] = keyed.Key
	}
	return found, nil
}

func (p *packageProfile) input() *profileInput {
	address := ""
	if p.Address != nil {
		address = *p.Address
	}
	models := make([]modelInput, len(p.Models))
	for index, model := range p.Models {
		models[index] = modelInput{model.Model, model.Label, model.Capabilities, model.InputPrice, model.OutputPrice, model.AudioPrice}
	}
	return &profileInput{Name: &p.Name, Protocol: &p.Protocol, Address: &address, Active: &p.Active, Models: &models}
}

func (k *keyedProfiles) routeInputs(written []packageRoute) []routeInput {
	inputs := make([]routeInput, len(written))
	for index, route := range written {
		inputs[index] = routeInput{Target: route.Target, Models: make([]string, len(route.Models)), Enabled: route.Enabled}
		for position, reference := range route.Models {
			if model := k.model(&reference); model != nil {
				inputs[index].Models[position] = model.ID
			}
		}
	}
	return inputs
}

func (k *keyedProfiles) model(reference *modelRef) *Model {
	profile := k.find(reference.Profile)
	if profile == nil {
		return nil
	}
	return profile.model(func(model *Model) bool { return model.Model == reference.Model })
}

func (p *Profile) properties() configuration.Snapshot {
	models := make([]map[string]any, len(p.Models))
	for index, model := range p.Models {
		models[index] = map[string]any{
			"model": model.Model, "label": model.Label, "capabilities": model.Capabilities,
			"input_price": model.InputPrice, "output_price": model.OutputPrice, "audio_minute_price": model.AudioPrice,
		}
	}
	return configuration.Snapshot{{Name: "name", Value: p.Name}, {Name: "protocol", Value: p.Protocol}, {Name: "base_url", Value: p.Address}, {Name: "is_active", Value: p.Active}, {Name: "models", Value: models}}
}

func (Section) Export(ctx context.Context) (any, error) {
	keyed, err := readKeyed(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := storedRoutes(ctx, db)
	if err != nil || len(stored) == 0 && len(keyed.profiles) == 0 {
		return nil, err
	}
	written := packageAI{Profiles: make([]packageProfile, len(keyed.profiles)), Routes: &[]packageRoute{}}
	references := map[string]modelRef{}
	for index := range keyed.profiles {
		profile := &keyed.profiles[index]
		exported := packageProfile{Key: keyed.keys[profile.ID], Name: profile.Name, Protocol: profile.Protocol, Address: &profile.Address, Active: profile.Active, Models: make([]packageModel, len(profile.Models))}
		for position, model := range profile.Models {
			capabilities := make([]string, len(model.Capabilities))
			for at, capability := range model.Capabilities {
				capabilities[at] = string(capability)
			}
			exported.Models[position] = packageModel{Model: model.Model, Label: model.Label, Capabilities: capabilities, InputPrice: model.InputPrice, OutputPrice: model.OutputPrice, AudioPrice: model.AudioPrice}
			references[model.ID] = modelRef{Profile: exported.Key, Model: model.Model}
		}
		written.Profiles[index] = exported
	}
	for _, route := range stored {
		exported := packageRoute{Target: route.Target, Models: []modelRef{}, Enabled: route.Enabled}
		for _, id := range route.Models {
			if reference, known := references[id]; known {
				exported.Models = append(exported.Models, reference)
			}
		}
		*written.Routes = append(*written.Routes, exported)
	}
	return written, nil
}

func (Section) Validate(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[packageAI](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	known, err := readKeyed(ctx)
	if err != nil {
		return nil, err
	}
	planned := known.clone()
	var issues []configuration.Issue
	keys, names := map[string]bool{}, map[string]bool{}
	for index := range written.Profiles {
		entry := &written.Profiles[index]
		path := fmt.Sprintf("profiles.%d", index)
		issues = append(issues, configuration.CheckKey(entry.Key, path+".key", keys)...)
		folded := text.Fold(strings.TrimSpace(entry.Name))
		if names[folded] {
			issues = append(issues, configuration.Issue{Path: path + ".name", Code: "duplicated_name", Message: "is declared more than once"})
		}
		names[folded] = true
		base := blankProfile(time.Unix(0, 0))
		if current := known.find(entry.Key); current != nil {
			base = *current
		}
		profile, problems := entry.input().onto(base)
		for _, problem := range problems {
			issues = append(issues, configuration.Issue{Path: path + "." + problem.Field, Code: "invalid_profile", Message: problem.Message})
		}
		if len(problems) == 0 {
			planned.put(entry.Key, profile)
		} else if known.find(entry.Key) != nil {
			planned.forget(entry.Key)
		}
	}
	if written.Routes == nil {
		return issues, nil
	}
	for index, route := range *written.Routes {
		for position := range route.Models {
			if planned.model(&route.Models[position]) == nil {
				issues = append(issues, configuration.Issue{Path: fmt.Sprintf("routes.%d.models.%d", index, position), Code: "unknown_model", Message: "must name a profile key and one of its models"})
			}
		}
	}
	if len(issues) > 0 {
		return issues, nil
	}
	tasks, err := module.Extensions[ai.Task](ctx)
	_, problems := buildRoutes(planned.profiles, tasks, planned.routeInputs(*written.Routes))
	for _, problem := range problems {
		issues = append(issues, configuration.Issue{Path: problem.Field, Code: "invalid_route", Message: problem.Message})
	}
	return issues, err
}

func (k *keyedProfiles) forget(key string) {
	k.profiles = slices.DeleteFunc(k.profiles, func(profile Profile) bool { return k.keys[profile.ID] == key })
}

type plannedProfile struct {
	item    configuration.Item
	profile Profile
}

type plannedRoutes struct {
	item    configuration.Item
	routes  []route
	reindex bool
}

type sectionPlan struct {
	profiles []plannedProfile
	routes   *plannedRoutes
}

func planProfile(known *keyedProfiles, entry *packageProfile, at time.Time) (planned plannedProfile, err error) {
	current := known.find(entry.Key)
	base := blankProfile(at)
	if current != nil {
		base = *current
		base.Updated = clock.ExactAt(at)
	}
	profile, problems := entry.input().onto(base)
	if len(problems) > 0 {
		return planned, fault.New(fault.Validation, "", "invalid AI provider in the package")
	}
	item := configuration.NewItem(sectionKey, profileItem, entry.Key, profile.Name)
	taken := slices.ContainsFunc(known.profiles, func(other Profile) bool {
		return known.keys[other.ID] != entry.Key && text.Fold(other.Name) == text.Fold(profile.Name)
	})
	changes := profile.properties().New()
	if current != nil {
		changes = configuration.Diff(current.properties(), profile.properties())
	}
	switch {
	case taken && (current == nil || current.Name != profile.Name):
		item = item.Conflicting(changes, codeNameTaken, "another AI provider is already named "+profile.Name, false)
	case current == nil:
		item = item.Created(changes)
	default:
		item = item.Compared(changes)
	}
	return plannedProfile{item, profile}, nil
}

func routeProperties(stored []route, names map[string]string) configuration.Snapshot {
	shown := make(configuration.Snapshot, len(stored))
	for index, route := range stored {
		models := make([]string, len(route.Models))
		for position, id := range route.Models {
			if models[position] = names[id]; models[position] == "" {
				models[position] = id
			}
		}
		shown[index] = configuration.Property{Name: route.Target, Value: map[string]any{"models": models, "enabled": route.Enabled}}
	}
	return shown
}

func (p *sectionPlan) blocking(written []packageRoute) *configuration.Item {
	for _, route := range written {
		for _, reference := range route.Models {
			for index := range p.profiles {
				item := &p.profiles[index].item
				if item.Key == reference.Profile && item.Action == configuration.SkipConflict {
					return item
				}
			}
		}
	}
	return nil
}

func (p *sectionPlan) planRoutes(ctx context.Context, known *keyedProfiles, written []packageRoute) error {
	all := known.clone()
	for index := range p.profiles {
		all.put(p.profiles[index].item.Key, p.profiles[index].profile)
	}
	tasks, err := module.Extensions[ai.Task](ctx)
	if err != nil {
		return err
	}
	proposed, problems := buildRoutes(all.profiles, tasks, all.routeInputs(written))
	if len(problems) > 0 {
		return fault.New(fault.Validation, "", "invalid AI routing in the package")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	current, err := storedRoutes(ctx, db)
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, profile := range all.profiles {
		for _, model := range profile.Models {
			names[model.ID] = all.keys[profile.ID] + ":" + model.Model
		}
	}
	before, after := routeProperties(current, names), routeProperties(proposed, names)
	for _, stored := range before {
		if !slices.ContainsFunc(after, func(planned configuration.Property) bool { return planned.Name == stored.Name }) {
			after = append(after, configuration.Property{Name: stored.Name})
		}
	}
	changes := configuration.Diff(before, after)
	item := configuration.NewItem(sectionKey, routingItem, routingKey, "AI routing")
	if blocked := p.blocking(written); blocked != nil {
		item = item.Conflicting(changes, codeNeedsProfile, "resolve the AI provider "+blocked.Label+" first: the routing uses it and it will not be saved", false)
	} else {
		item = item.Compared(changes)
	}
	p.routes = &plannedRoutes{item, proposed, embeddingChanged(tasks, routingOf(current), routingOf(proposed))}
	return nil
}

func reconcile(ctx context.Context, content any, at time.Time) (*sectionPlan, error) {
	written, issue := configuration.ParseSection[packageAI](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	known, err := readKeyed(ctx)
	if err != nil {
		return nil, err
	}
	plan := &sectionPlan{profiles: make([]plannedProfile, len(written.Profiles))}
	for index := range written.Profiles {
		if plan.profiles[index], err = planProfile(known, &written.Profiles[index], at); err != nil {
			return nil, err
		}
	}
	if written.Routes != nil {
		err = plan.planRoutes(ctx, known, *written.Routes)
	}
	return plan, err
}

func (Section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plan, err := reconcile(ctx, content, time.Unix(0, 0))
	if err != nil {
		return nil, err
	}
	items := configuration.ItemsOf(plan.profiles, func(planned *plannedProfile) configuration.Item { return planned.item })
	if plan.routes != nil {
		items = append(items, plan.routes.item)
	}
	return items, nil
}

func (Section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	plan, err := reconcile(ctx, run.Content, run.Applied.At)
	if err != nil {
		return err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return err
	}
	for index := range plan.profiles {
		planned := &plan.profiles[index]
		if run.Decisions.Executes(&planned.item) {
			if err := saveProfile(ctx, tx, &planned.profile); err != nil {
				return err
			}
		} else if planned.item.Action != configuration.Unchanged {
			continue
		}
		if err := keys.Assign(ctx, tx, profileKind, planned.profile.ID, planned.item.Key); err != nil {
			return err
		}
		run.Applied.Resolve(profileKind, planned.item.Key, planned.profile.ID)
	}
	if plan.routes == nil || !run.Decisions.Executes(&plan.routes.item) {
		return nil
	}
	if err := saveRoutes(ctx, tx, plan.routes.routes); err != nil || !plan.routes.reindex {
		return err
	}
	return requestReindex(ctx, tx)
}

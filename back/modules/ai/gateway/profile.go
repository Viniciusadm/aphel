package gateway

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/secrets"
	"aphel/tenant"
	"aphel/text"
)

const (
	profileKind = "ai.profile"
	secretOwner = "ai_profile"
	secretName  = "api_key"

	codeProfileNotFound = "ai_profile_not_found"
	codeNameTaken       = "ai_profile_name_taken"

	mostProfiles     = 20
	mostModels       = 30
	longestName      = 80
	longestModel     = 120
	longestAddress   = 500
	invalidProfile   = "invalid AI provider"
	capabilitiesText = "must be chat, tools, structured, embeddings, transcription or files"
)

type Model struct {
	ID           string          `json:"id"`
	Model        string          `json:"model"`
	Label        *string         `json:"label"`
	Capabilities []ai.Capability `json:"capabilities"`
	InputPrice   *Price          `json:"input_price"`
	OutputPrice  *Price          `json:"output_price"`
	AudioPrice   *Price          `json:"audio_minute_price"`
}

func (m *Model) supports(capability ai.Capability) bool {
	return slices.Contains(m.Capabilities, capability)
}

func (m *Model) serves(capabilities []ai.Capability) bool {
	return !slices.ContainsFunc(capabilities, func(needed ai.Capability) bool { return !m.supports(needed) })
}

type Profile struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Protocol string      `json:"protocol"`
	Address  string      `json:"base_url"`
	Active   bool        `json:"is_active"`
	Keyed    bool        `json:"api_key_configured"`
	Models   []Model     `json:"models"`
	Created  clock.Exact `json:"created_at"`
	Updated  clock.Exact `json:"updated_at"`
}

type modelInput struct {
	Model        string   `json:"model"`
	Label        *string  `json:"label"`
	Capabilities []string `json:"capabilities"`
	InputPrice   *Price   `json:"input_price"`
	OutputPrice  *Price   `json:"output_price"`
	AudioPrice   *Price   `json:"audio_minute_price"`
}

type profileInput struct {
	_        payload.Strict
	Name     *string       `json:"name"`
	Protocol *string       `json:"protocol"`
	Address  *string       `json:"base_url"`
	Key      *string       `json:"api_key"`
	Active   *bool         `json:"is_active"`
	Models   *[]modelInput `json:"models"`
}

func (p *Profile) snapshot() map[string]any {
	return map[string]any{"name": p.Name, "protocol": p.Protocol, "base_url": p.Address, "is_active": p.Active, "models": p.Models}
}

func (p *Profile) secret() secrets.Key {
	return secrets.Key{OwnerType: secretOwner, OwnerID: p.ID, Name: secretName}
}

func (p *Profile) model(matches func(*Model) bool) *Model {
	for index := range p.Models {
		if matches(&p.Models[index]) {
			return &p.Models[index]
		}
	}
	return nil
}

func blankProfile(at time.Time) Profile {
	return Profile{ID: clock.NewID(), Protocol: OpenAI, Active: true, Models: []Model{}, Created: clock.ExactAt(at), Updated: clock.ExactAt(at)}
}

func usualAddress(protocol string) string {
	switch protocol {
	case Anthropic:
		return "https://api.anthropic.com"
	case OpenAI:
		return "https://api.openai.com/v1"
	}
	return ""
}

func (i *modelInput) tidy(current []Model, path string, problems *fault.Problems) Model {
	model := Model{ID: clock.NewID(), Model: strings.TrimSpace(i.Model), Capabilities: []ai.Capability{}, InputPrice: i.InputPrice, OutputPrice: i.OutputPrice, AudioPrice: i.AudioPrice}
	if known := slices.IndexFunc(current, func(known Model) bool { return known.Model == model.Model }); known >= 0 {
		model.ID = current[known].ID
	}
	for index, written := range i.Capabilities {
		capability := ai.Capability(written)
		switch {
		case !slices.Contains(ai.Capabilities, capability):
			problems.Check(fmt.Sprintf("%s.capabilities.%d", path, index), capabilitiesText)
		case !model.supports(capability):
			model.Capabilities = append(model.Capabilities, capability)
		}
	}
	if len(model.Capabilities) == 0 {
		problems.Check(path+".capabilities", "choose at least one capability")
	}
	if i.Label != nil && strings.TrimSpace(*i.Label) != "" {
		label := text.Cut(strings.TrimSpace(*i.Label), longestModel)
		model.Label = &label
	}
	for _, priced := range []struct {
		name  string
		price *Price
	}{{"input_price", i.InputPrice}, {"output_price", i.OutputPrice}, {"audio_minute_price", i.AudioPrice}} {
		if priced.price != nil && (priced.price.amount().IsNegative() || priced.price.amount().GreaterThan(mostPrice)) {
			problems.Check(path+"."+priced.name, "must be between 0 and 10000")
		}
	}
	return model
}

func tidyModels(current []Model, inputs []modelInput, problems *fault.Problems) []Model {
	if len(inputs) > mostModels {
		problems.Check("models", "at most 30 models")
		return []Model{}
	}
	seen := map[string]bool{}
	models := make([]Model, 0, len(inputs))
	for index := range inputs {
		path := fmt.Sprintf("models.%d", index)
		name := strings.TrimSpace(inputs[index].Model)
		switch {
		case name == "" || len([]rune(name)) > longestModel:
			problems.Check(path+".model", "must have between 1 and 120 characters")
			continue
		case seen[name]:
			problems.Check(path+".model", "this model is already listed")
			continue
		}
		seen[name] = true
		models = append(models, inputs[index].tidy(current, path, problems))
	}
	return models
}

func (i *profileInput) onto(profile Profile) (Profile, fault.Problems) {
	var problems fault.Problems
	if i.Name != nil {
		name := strings.Join(strings.Fields(*i.Name), " ")
		if name == "" || len([]rune(name)) > longestName {
			problems.Check("name", "must have between 1 and 80 characters")
		} else {
			profile.Name = name
		}
	}
	if i.Protocol != nil {
		if validProtocol(*i.Protocol) {
			profile.Protocol = *i.Protocol
		} else {
			problems.Check("protocol", "must be anthropic, openai_compatible or plugin:<provider plugin>")
		}
	}
	if i.Address != nil {
		profile.Address = strings.TrimRight(strings.TrimSpace(*i.Address), "/")
	}
	if profile.Address == "" {
		profile.Address = usualAddress(profile.Protocol)
	}
	web := strings.HasPrefix(profile.Address, "https://") || strings.HasPrefix(profile.Address, "http://")
	hosted := strings.HasPrefix(profile.Protocol, pluginPrefix) && profile.Address == ""
	if !hosted && (!web || len([]rune(profile.Address)) > longestAddress) {
		problems.Check("base_url", "must be an http or https address")
	}
	if i.Active != nil {
		profile.Active = *i.Active
	}
	if i.Models != nil {
		profile.Models = tidyModels(profile.Models, *i.Models, &problems)
	}
	return profile, problems
}

func profileNotFound() error {
	return fault.New(fault.NotFound, codeProfileNotFound, "the AI provider was not found")
}

func Profiles(ctx context.Context) ([]Profile, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := storedProfiles(ctx, db)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(profiles))
	for index := range profiles {
		ids[index] = profiles[index].ID
	}
	configured, err := secrets.Configured(ctx, secretOwner, ids...)
	for index := range profiles {
		profiles[index].Keyed = slices.ContainsFunc(configured, func(key secrets.Key) bool { return key.OwnerID == profiles[index].ID })
	}
	return append([]Profile{}, profiles...), err
}

func findProfile(ctx context.Context, written string) (*Profile, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, profileNotFound()
	}
	profiles, err := Profiles(ctx)
	if err != nil {
		return nil, err
	}
	for index := range profiles {
		if profiles[index].ID == id {
			return &profiles[index], nil
		}
	}
	return nil, profileNotFound()
}

func (i *profileInput) apply(ctx context.Context, current Profile) (Profile, error) {
	profile, problems := i.onto(current)
	if len(problems) > 0 {
		return profile, problems.Failure(invalidProfile)
	}
	taken, err := nameTaken(ctx, profile.Name, profile.ID)
	if err == nil && taken {
		err = fault.New(fault.Conflict, codeNameTaken, "another AI provider already has this name")
	}
	return profile, err
}

func (i *profileInput) keepKey(ctx context.Context, tx *database.Tx, profile *Profile) error {
	if key := strings.TrimSpace(*i.Key); key != "" {
		return secrets.Store(ctx, tx, profile.secret(), key)
	}
	return secrets.Remove(ctx, tx, profile.secret())
}

func (p *Profile) announce(ctx context.Context, tx *database.Tx, event string, changes []change.Field) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: profileKind, ID: p.ID}, Type: event, Payload: map[string]any{"name": p.Name, "protocol": p.Protocol}, Changes: changes,
	})
}

func (i *profileInput) save(ctx context.Context, before any, profile *Profile, event string) (*Profile, error) {
	changes, err := change.Between(before, profile.snapshot())
	if err != nil {
		return nil, err
	}
	if i.Key != nil {
		changes = append(changes, change.Redacted("api_key"))
	}
	if len(changes) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveProfile(ctx, tx, profile); err != nil {
			return err
		}
		if i.Key != nil {
			if err := i.keepKey(ctx, tx, profile); err != nil {
				return err
			}
		}
		return profile.announce(ctx, tx, event, changes)
	})
	if err != nil {
		return nil, err
	}
	return findProfile(ctx, profile.ID)
}

func createProfile(ctx context.Context, input *profileInput) (*Profile, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	known, err := storedProfiles(ctx, db)
	switch {
	case err != nil:
		return nil, err
	case len(known) >= mostProfiles:
		return nil, fault.New(fault.Validation, "too_many_ai_profiles", "an organization can have at most 20 AI providers")
	case input.Name == nil || input.Protocol == nil:
		return nil, fault.Field(invalidProfile, "name", "name and protocol are required")
	}
	profile, err := input.apply(ctx, blankProfile(clock.Now()))
	if err != nil {
		return nil, err
	}
	return input.save(ctx, nil, &profile, "ai_profile.created")
}

func updateProfile(ctx context.Context, id string, input *profileInput, expected *time.Time) (*Profile, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := findProfile(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.Updated.Time); err != nil {
		return nil, err
	}
	profile, err := input.apply(ctx, *current)
	if err != nil {
		return nil, err
	}
	profile.Updated = clock.ExactAt(clock.Now())
	saved, err := input.save(ctx, current.snapshot(), &profile, "ai_profile.updated")
	if err == nil && saved == nil {
		return current, nil
	}
	return saved, err
}

func deleteProfile(ctx context.Context, id string) error {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return err
	}
	profile, err := findProfile(ctx, id)
	if err != nil {
		return err
	}
	changes, err := change.Between(profile.snapshot(), nil)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := secrets.RemoveOwner(ctx, tx, secretOwner, profile.ID); err != nil {
			return err
		}
		if err := removeProfile(ctx, tx, profile.ID); err != nil {
			return err
		}
		return profile.announce(ctx, tx, "ai_profile.deleted", changes)
	})
}

func revealKey(ctx context.Context, profile *Profile) (string, error) {
	key, err := secrets.Reveal(ctx, profile.secret())
	if err != nil || key == nil {
		return "", err
	}
	return strings.TrimSpace(*key), nil
}

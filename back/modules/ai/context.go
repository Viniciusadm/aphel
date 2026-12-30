package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/modules/ai/gateway"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	codeRecordNotFound = "ai_record_not_found"
	codeUnsupported    = "ai_unsupported_record_type"
	longestContext     = 30_000
	longestValue       = 1_000
	customFields       = "custom_fields"
)

var (
	peopleKeys  = []string{"owner", "contact", "author"}
	nameParts   = []string{"first_name", "last_name"}
	skippedKeys = []string{"id", "created_by", "possible_duplicates", "links"}
)

type policy struct {
	blocked  map[string]bool
	custom   map[string]bool
	personal bool
}

func policyOf(ctx context.Context, kind string, personal bool) (*policy, error) {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	known, err := fields.Visible(ctx, entity)
	if err != nil {
		return nil, err
	}
	found := &policy{map[string]bool{}, map[string]bool{}, personal}
	for index := range known.Fields {
		resolved := &known.Fields[index]
		if !resolved.Usable() {
			continue
		}
		excluded := resolved.Sensitive || resolved.Personal && !personal
		switch {
		case resolved.Custom() && !excluded:
			found.custom[resolved.Key] = true
		case !resolved.Custom() && excluded:
			found.blocked[resolved.Key] = true
		}
	}
	if slices.ContainsFunc(nameParts, func(part string) bool { return found.blocked[part] }) {
		found.blocked["name"] = true
	}
	for key := range found.blocked {
		if reference, isReference := strings.CutSuffix(key, "_id"); isReference {
			found.blocked[reference] = true
		}
	}
	return found, nil
}

func entityOf(ctx context.Context, kind string) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	return registry.Require(kind)
}

func compact(value any) any {
	switch value := value.(type) {
	case map[string]any:
		if label := ai.LabelOf(value); label != nil {
			return *label
		}
		return nil
	case []any:
		kept := []any{}
		for _, item := range value {
			if short := compact(item); !blank(short) {
				kept = append(kept, short)
			}
		}
		return kept
	case string:
		return text.Truncate(value, longestValue)
	}
	return value
}

func blank(value any) bool { return (&ai.Section{Data: value}).Empty() }

func (p *policy) clean(value any) any {
	values, isObject := value.(map[string]any)
	if !isObject {
		return nil
	}
	cleaned := map[string]any{}
	for key, value := range values {
		if slices.Contains(skippedKeys, key) || strings.HasSuffix(key, "_id") || p.blocked[key] || !p.personal && slices.Contains(peopleKeys, key) {
			continue
		}
		short := compact(value)
		if key == customFields {
			short = p.cleanCustom(value)
		}
		if !blank(short) {
			cleaned[key] = short
		}
	}
	return cleaned
}

func (p *policy) cleanCustom(value any) any {
	values, _ := value.(map[string]any)
	cleaned := map[string]any{}
	for key, value := range values {
		if short := compact(value); p.custom[key] && !blank(short) {
			cleaned[key] = short
		}
	}
	return cleaned
}

func plain(value any) (found any, err error) {
	written, err := payload.Encode(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(written))
	decoder.UseNumber()
	return found, decoder.Decode(&found)
}

func cleaner(personal bool) func(context.Context, string, any) (any, error) {
	policies := map[string]*policy{}
	return func(ctx context.Context, kind string, value any) (any, error) {
		known, loaded := policies[kind]
		if !loaded {
			known, _ = policyOf(ctx, kind, personal)
			policies[kind] = known
		}
		if known == nil {
			return nil, nil
		}
		value, err := plain(value)
		if err != nil {
			return nil, err
		}
		return known.clean(value), nil
	}
}

func requireTitled(ctx context.Context, kind string) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	if entity := registry.Find(kind); entity == nil || entity.Title == "" {
		return fault.New(fault.Validation, codeUnsupported, "record_type must name a registered entity with a title")
	}
	return nil
}

func recordNotFound() error {
	return fault.New(fault.NotFound, codeRecordNotFound, "record not found")
}

type contexts struct{}

func (contexts) Build(ctx context.Context, kind, id string, depth ai.Depth) (*ai.RecordContext, error) {
	settings, err := gateway.SettingsOf(ctx)
	if err != nil {
		return nil, err
	}
	return buildContext(ctx, kind, id, settings.Personal, depth)
}

func buildContext(ctx context.Context, kind, written string, personal bool, depth ai.Depth) (*ai.RecordContext, error) {
	if err := requireTitled(ctx, kind); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, recordNotFound()
	}
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	values, err := records.Load(ctx, entity, id)
	switch {
	case err != nil && !fault.Forbids(err):
		return nil, err
	case values == nil:
		return nil, recordNotFound()
	}
	clean := cleaner(personal)
	cleaned, err := clean(ctx, kind, values)
	if err != nil {
		return nil, err
	}
	built := &ai.RecordContext{Type: kind, ID: id, Label: ai.TitleOf(entity, values), EntityLabel: entity.Plural("en")}
	built.Values, _ = cleaned.(map[string]any)
	built.Sources = []ai.Source{{Type: kind, ID: id, Label: built.Label}}
	shown := map[string]any{"record_type": built.EntityLabel, "record": cleaned}
	if depth == ai.Full {
		request := &ai.ContextRequest{Type: kind, ID: id, Values: values, Personal: personal, Clean: clean}
		if err := extend(ctx, built, request, shown); err != nil {
			return nil, err
		}
	}
	content, err := payload.Encode(shown)
	built.Text = text.Truncate(string(content), longestContext)
	return built, err
}

func extend(ctx context.Context, built *ai.RecordContext, request *ai.ContextRequest, shown map[string]any) error {
	sources, err := module.Extensions[*ai.ContextSource](ctx)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if !source.Applies(request.Type) {
			continue
		}
		sections, err := source.Sections(ctx, request)
		if err != nil {
			slog.WarnContext(ctx, "AI context source failed, leaving its section out", "source", source.Key, "record_type", request.Type, "error", err)
			continue
		}
		for index := range sections {
			section := &sections[index]
			built.Sources = append(built.Sources, section.Sources...)
			if section.Data, err = plain(section.Data); err != nil {
				return err
			}
			if !section.Empty() {
				shown[section.Key] = section.Data
			}
		}
	}
	return nil
}

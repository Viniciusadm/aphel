package site

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/provisioning"
	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/site/blocks"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const codePack = "plugin_pack_invalid"

var (
	appearanceSeeds = &provisioning.Provisioner{Kind: site.AppearanceEntity, Apply: provisionAppearance}
	linkSeeds       = &provisioning.Provisioner{Kind: "site.link", Apply: provisionLink}
	homeSeeds       = &provisioning.Provisioner{Kind: "site.home", Apply: provisionHome}
	redirectSeeds   = &provisioning.Provisioner{Kind: "site.redirect", Apply: provisionRedirect}
)

func badSeed(request *provisioning.Request, problem string) error {
	return fault.New(fault.Validation, codePack, request.Key+": "+problem)
}

func outcome(action provisioning.Action, id string, applied object) (*provisioning.Outcome, error) {
	content, err := blocks.Encode(applied)
	return &provisioning.Outcome{Action: action, ID: id, Applied: json.RawMessage(content)}, err
}

func unchanged(action provisioning.Action, existing *provisioning.Existing) *provisioning.Outcome {
	return &provisioning.Outcome{Action: action, ID: existing.ID, Applied: existing.Applied}
}

func sameContent(applied object, stored json.RawMessage) bool {
	mine, err := blocks.Encode(applied)
	if err != nil {
		return false
	}
	theirs, err := blocks.Encode(parsed(string(stored)))
	return err == nil && mine == theirs
}

func (n *NavigationItem) applied() object {
	shown := object{"id": n.ID, "label": n.Label, "url": nil, "target": nil}
	if n.URL != nil {
		shown["url"] = *n.URL
	}
	if n.Target != nil {
		shown["target"] = *n.Target
	}
	return shown
}

func provisionLink(ctx context.Context, request *provisioning.Request) (*provisioning.Outcome, error) {
	var wanted NavigationItem
	if payload.Decode(request.Data, &wanted) != nil || (wanted.Target != nil) == (wanted.URL != nil) || len(wanted.Children) > 0 {
		return nil, badSeed(request, "a site link needs an id, a label and either a target or a url")
	}
	_, settings, err := settingsOf(ctx)
	if err != nil {
		return nil, err
	}
	action := provisioning.Created
	position := slices.IndexFunc(settings.Navigation, func(known NavigationItem) bool { return known.ID == wanted.ID })
	switch existing := request.Existing; {
	case existing != nil && position < 0:
		return unchanged(provisioning.Removed, existing), nil
	case existing != nil && !sameContent(settings.Navigation[position].applied(), existing.Applied):
		return unchanged(provisioning.UserChanged, existing), nil
	case existing != nil:
		settings.Navigation[position], action = wanted, provisioning.Updated
	case position >= 0:
		return outcome(provisioning.Kept, wanted.ID, settings.Navigation[position].applied())
	default:
		settings.Navigation = append(settings.Navigation, wanted)
	}
	if err := saveSettings(ctx, settings); err != nil {
		return nil, err
	}
	return outcome(action, wanted.ID, wanted.applied())
}

func provisionHome(ctx context.Context, request *provisioning.Request) (*provisioning.Outcome, error) {
	wanted := textAt(parsed(string(request.Data)), "target")
	if parseTarget(wanted) == nil {
		return nil, badSeed(request, "a site home needs a target")
	}
	_, settings, err := settingsOf(ctx)
	if err != nil {
		return nil, err
	}
	if existing := request.Existing; existing != nil {
		applied, _ := at(parsed(string(existing.Applied)), "target").(string)
		if filledRaw(settings.Home) == applied {
			return unchanged(provisioning.Kept, existing), nil
		}
		return unchanged(provisioning.UserChanged, existing), nil
	}
	if settings.Home != nil {
		return outcome(provisioning.Kept, request.Key, object{"target": *settings.Home})
	}
	settings.Home = &wanted
	if err := saveSettings(ctx, settings); err != nil {
		return nil, err
	}
	return outcome(provisioning.Created, request.Key, object{"target": wanted})
}

func provisionRedirect(ctx context.Context, request *provisioning.Request) (*provisioning.Outcome, error) {
	var wanted newRedirect
	if payload.Decode(request.Data, &wanted) != nil {
		return nil, badSeed(request, "a site redirect needs a source_path and a target")
	}
	source, err := checkedSource(wanted.Source)
	if err != nil {
		return nil, err
	}
	current, _, err := pathRedirectFrom(ctx, source)
	if err != nil {
		return nil, err
	}
	switch existing := request.Existing; {
	case existing != nil && current != nil:
		return unchanged(provisioning.Kept, existing), nil
	case existing != nil:
		return unchanged(provisioning.Removed, existing), nil
	case current != nil:
		return outcome(provisioning.Kept, request.Key, object{"source_path": source, "target": current.Target})
	}
	circumstances := change.From(ctx)
	circumstances.IP = nil
	wanted.Source = source
	made, err := addPathRedirect(change.With(ctx, circumstances), &wanted)
	if err != nil {
		return nil, err
	}
	return outcome(provisioning.Created, request.Key, object{"source_path": made.Source, "target": made.Target})
}

func seededValues(data any) (string, error) {
	requested := object{}
	if key, chosen := at(data, "preset").(string); chosen {
		known := presets()
		index := slices.IndexFunc(known, func(one preset) bool { return one.Key == key })
		if index < 0 {
			return "", badAppearance("unknown appearance preset " + key)
		}
		requested = maps.Clone(known[index].Values)
	}
	values, _ := at(data, "values").(object)
	maps.Copy(requested, values)
	checked, err := checkedAppearance(requested)
	if err != nil {
		return "", err
	}
	return blocks.Encode(checked)
}

func requireAppearance(ctx context.Context, entity string) error {
	if entity != site.AppearanceEntity {
		return badAppearance("unknown appearance entity")
	}
	return access.Require(ctx, canStyle)
}

func provisionAppearance(ctx context.Context, request *provisioning.Request) (*provisioning.Outcome, error) {
	entity := request.Target
	if entity == "" {
		entity = site.AppearanceEntity
	}
	if err := requireAppearance(ctx, entity); err != nil {
		return nil, err
	}
	data := parsed(string(request.Data))
	target, present := at(data, "target").(string)
	if !present {
		return nil, badAppearance("appearance provisioning needs a target")
	}
	values, err := seededValues(data)
	if err != nil {
		return nil, err
	}
	seed := request.Pack + ":" + request.Key
	known, err := firstRecord(ctx, site.AppearanceEntity, query.Where("target", query.Eq, target))
	if err != nil {
		return nil, err
	}
	if known == nil {
		if known, err = seedAppearance(ctx, record.Values{"target": target, "draft_values": values, seedKey: seed}); err != nil {
			return nil, err
		}
	} else if textAt(known, seedKey) != seed || textAt(known, stateField) == publication.Published || textAt(known, "draft_values") != values {
		return &provisioning.Outcome{Action: provisioning.Kept, ID: textAt(known, "id"), Applied: request.Data}, nil
	}
	if err := publishSeed(ctx, known, "pack:"+seed); err != nil {
		return nil, err
	}
	return &provisioning.Outcome{Action: provisioning.Created, ID: textAt(known, "id"), Applied: request.Data}, nil
}

func seedAppearance(ctx context.Context, values record.Values) (object, error) {
	entity, known, err := module.EnabledEntity(ctx, site.AppearanceEntity)
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, badAppearance("unknown appearance entity")
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	starter := change.ActorOf(scope)
	execution, err := change.ModuleExecution(ctx, site.Key, "site.appearance.provision", &starter)
	if err != nil {
		return nil, err
	}
	input, err := records.InputFrom(values)
	if err != nil {
		return nil, err
	}
	ctx = execution.Within(access.With(ctx, scope.ActingAs(change.ModuleExecutor, site.Key)))
	id, err := records.Create(ctx, entity, input)
	if err != nil {
		return nil, err
	}
	stored, err := records.Load(ctx, entity, id)
	if err != nil {
		return nil, err
	}
	return plainObject(stored)
}

func publishSeed(ctx context.Context, known object, key string) error {
	version, err := time.Parse(time.RFC3339Nano, textAt(known, "updated_at"))
	if err != nil {
		return fault.New(fault.Internal, "", err.Error())
	}
	revision, err := publication.CaptureDraft.Call(ctx, publication.CaptureInput{
		RecordType: site.AppearanceEntity, RecordID: textAt(known, "id"), ExpectedVersion: &version,
	})
	if err != nil {
		return err
	}
	requested, err := publication.RequestPublish.Call(ctx, publication.RequestInput{RevisionID: revision.ID, Key: key})
	if err != nil {
		return err
	}
	if requested.Status != publication.Completed {
		return fault.New(fault.Validation, codePending, "the appearance is awaiting publication; resolve the publication request before completing the pack")
	}
	return nil
}

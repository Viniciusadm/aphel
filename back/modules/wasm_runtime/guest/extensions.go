package guest

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/access"
	"aphel/database"
	"aphel/fault"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/tenant"
)

const (
	codeHookUndeclared      = "plugin_hook_not_declared"
	codeHookTimeout         = "plugin_hook_timeout"
	codePointNotOwned       = "plugin_point_not_owned"
	codeContributionTimeout = "plugin_contribution_timeout"
	largestHook             = 64 << 10
	filterHook              = "filter"
)

func hookSubject(declared *manifest.DeclaredHook, kind, id *string) (recordType, record string, err error) {
	if kind != nil {
		recordType = *kind
	}
	if declared.RecordType != manifest.Everything && declared.RecordType != recordType {
		return "", "", invalid("the hook %s is declared for %s", declared.Key, declared.RecordType)
	}
	if id == nil {
		return recordType, "", nil
	}
	if recordType == "" {
		return "", "", invalid("record_id %s needs a record_type", *id)
	}
	record, err = recordID(*id)
	return recordType, record, err
}

func hookValues(written string) (json.RawMessage, error) {
	if len(written) > largestHook {
		return nil, invalid("the hook payload exceeds %d bytes", largestHook)
	}
	values, err := optionalInput(written)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.TrimSpace(string(values)), "{") {
		return nil, invalid("the hook values must be a JSON object")
	}
	return values, nil
}

func (c *call) runHook(ctx context.Context, key string, kind, id *string, written string) (string, error) {
	if c.inHook || c.readOnly {
		return "", fault.New(fault.Conflict, codeWriteInHook, "plugins cannot run their hooks from inside another hook")
	}
	declared := c.plugin.Manifest.DeclaredHook(key)
	if declared == nil {
		return "", fault.Newf(fault.NotFound, codeHookUndeclared, "the plugin does not declare the hook %s in [[hooks.declare]]", key)
	}
	values, err := hookValues(written)
	if err != nil {
		return "", err
	}
	recordType, record, err := hookSubject(declared, kind, id)
	if err != nil {
		return "", err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return "", err
	}
	subscribers := current.Subscribers(key, recordType)
	if len(subscribers) == 0 {
		return string(values), nil
	}
	filtered, err := dispatch(ctx, subscribers, &HookCall{Hook: key, RecordType: recordType, RecordID: record, Values: string(values), Custom: "{}"})
	if err != nil {
		return "", late(ctx, err, "the subscribers of "+key+" did not finish within the plugin call time", codeHookTimeout)
	}
	if declared.Kind != filterHook {
		return string(values), nil
	}
	return filtered, nil
}

func dispatch(ctx context.Context, subscribers []*catalog.Plugin, wanted *HookCall) (filtered string, err error) {
	ctx, origin, err := withOrigin(database.Detached(ctx))
	if err != nil {
		return "", err
	}
	wanted.Actor = ActorIn(origin)
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		filtered, _, err = RunSubscribers(ctx, tx, subscribers, wanted)
		return err
	})
	return filtered, err
}

func (c *call) ownPoint(key string) (*manifest.Point, error) {
	point := c.plugin.Manifest.DeclaredPoint(key)
	if point == nil {
		return nil, fault.Newf(fault.Forbidden, codePointNotOwned, "the plugin does not declare the point %s in [[points]]", key)
	}
	return point, nil
}

func (c *call) contributions(ctx context.Context, point string) ([]Contribution, error) {
	if _, err := c.ownPoint(point); err != nil {
		return nil, err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	found := []Contribution{}
	for _, plugin := range current.Plugins {
		for _, known := range plugin.Manifest.Contribute {
			if known.Point != point {
				continue
			}
			data, err := encoded(known.Data)
			if err != nil {
				return nil, err
			}
			found = append(found, Contribution{Plugin: plugin.Key, Name: known.Name, Title: known.Title, Data: data})
		}
	}
	slices.SortFunc(found, func(left, right Contribution) int {
		return cmp.Or(cmp.Compare(left.Plugin, right.Plugin), cmp.Compare(left.Name, right.Name))
	})
	return found, nil
}

func (c *call) callContribution(ctx context.Context, point, contributor, name, written string) (string, error) {
	if c.inHook || c.readOnly {
		return "", fault.New(fault.Conflict, codeWriteInHook, "plugins cannot call contributions from inside a hook")
	}
	declared, err := c.ownPoint(point)
	if err != nil {
		return "", err
	}
	if !declared.Backend {
		return "", invalid("the point %s only carries data; read it with contributions", point)
	}
	input, err := optionalInput(written)
	if err != nil {
		return "", err
	}
	target, err := catalog.Enabled(ctx, contributor)
	if err != nil {
		return "", err
	}
	if target == nil {
		return "", fault.Newf(fault.NotFound, codeContributionUnknown, "the plugin %s is not installed or is disabled", contributor)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return "", err
	}
	output, err := OnContribution(access.With(ctx, scope.Origin()), target, point, name, input)
	if err != nil {
		return "", late(ctx, err, "the contribution "+contributor+"."+name+" did not finish within the plugin call time", codeContributionTimeout)
	}
	return string(output), nil
}

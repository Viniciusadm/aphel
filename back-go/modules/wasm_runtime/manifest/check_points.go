package manifest

import (
	"fmt"
	"slices"
	"strings"
)

const (
	mostPoints        = 32
	mostProvided      = 64
	mostContributions = 128
	LongestTimeout    = 180
	usualTimeout      = 30
)

func (i *inspection) declaredHooks() {
	for index := range i.Hooks.Declare {
		declared := &i.Hooks.Declare[index]
		path := fmt.Sprintf("hooks.declare[%d]", index)
		i.refuse(!i.dottedOwn(declared.Key) || repeated(i.Hooks.Declare, index, func(hook *DeclaredHook) string { return hook.Key }), path+".key", ownKeyShape)
		i.refuse(declared.RecordType != Everything && !slices.Contains(i.RecordTypes(), declared.RecordType), path+".record_type", "must be `*` or an entity of this plugin")
		i.check(path+".input_schema", declared.Input.problem(schemaShape))
		i.check(path+".output_schema", declared.Output.problem(schemaShape))
		i.refuse(!slices.Contains([]string{"veto", "filter", "action"}, declared.Kind), path+".kind", "must be veto, filter or action")
		i.check(path+".description", sized(declared.Description, longestText))
	}
}

func (i *inspection) points() {
	i.check("points", atMost(len(i.Points), mostPoints, "points"))
	for index := range i.Points {
		point := &i.Points[index]
		path := fmt.Sprintf("points[%d]", index)
		i.pointKey(path, point.Key, repeated(i.Points, index, func(known *Point) string { return known.Key }))
		i.check(path+".description", sized(point.Description, longestText))
		i.check(path+".data_schema", point.Data.valid(validSchema))
		i.check(path+".input_schema", point.Input.valid(validSchema))
		i.check(path+".output_schema", point.Output.valid(validSchema))
	}
	i.check("slots", atMost(len(i.Slots), mostPoints, "slots"))
	for index := range i.Slots {
		slot := &i.Slots[index]
		path := fmt.Sprintf("slots[%d]", index)
		i.pointKey(path, slot.Key, repeated(i.Slots, index, func(known *Slot) string { return known.Key }))
		i.check(path+".description", sized(slot.Description, longestText))
	}
}

func (i *inspection) pointKey(path, key string, taken bool) {
	i.refuse(taken || len(key) > longestHookName || !i.dottedOwn(key), path+".key", ownKeyShape)
}

func (i *inspection) contributions() {
	others := slices.DeleteFunc(slices.Clone(i.host.Points), func(point OwnedPoint) bool { return point.Owner == i.Key })
	offered := append(i.OwnPoints(), others...)
	for index := range i.Contribute {
		contribution := &i.Contribute[index]
		path := fmt.Sprintf("contribute[%d]", index)
		if point := find(offered, func(known *OwnedPoint) bool { return known.Key == contribution.Point }); point != nil {
			if point.Data != nil {
				if err := point.Data.Match(contribution.Data); err != nil {
					i.check(path+".data", fmt.Sprintf("does not match the data schema of %s: %s", point.Key, err))
				}
			}
			continue
		}
		owner, _, _ := strings.Cut(contribution.Point, ".")
		i.refuse(owner == i.Key || slices.ContainsFunc(others, func(point OwnedPoint) bool { return point.Owner == owner }), path+".point",
			fmt.Sprintf("%s does not offer the point %s", owner, contribution.Point))
	}
}

func dotted(key string) bool {
	if len(key) > longestHookName || !strings.Contains(key, ".") {
		return false
	}
	for segment := range strings.SplitSeq(key, ".") {
		if !isKey(segment, longestKey) {
			return false
		}
	}
	return true
}

func operationSchema(schema Schema) string {
	if schema != nil && schema["type"] != "object" {
		return "must be a JSON Schema whose type is `object`"
	}
	return schema.problem(fmt.Sprintf("must have at most %d bytes", LongestSchema))
}

func (i *inspection) provided() {
	i.check("provides.operations", atMost(len(i.Provides.Operations), mostProvided, "operations"))
	for index := range i.Provides.Operations {
		operation := &i.Provides.Operations[index]
		path := fmt.Sprintf("provides.operations[%d]", index)
		i.refuse(!dotted(operation.Key), path+".key", "must be dotted lowercase segments such as `module.verb`")
		i.refuse(repeated(i.Provides.Operations, index, func(known *ProvidedOperation) string { return known.Key }), path+".key", "must be unique")
		i.check(path+".description", sized(operation.Description, longestText))
		i.check(path+".input_schema", operationSchema(operation.Input))
		i.check(path+".output_schema", operationSchema(operation.Output))
		i.refuse(operation.AI && operation.Input == nil, path+".input_schema", "is required when the operation is offered to AI agents (`ai = true`)")
		i.refuse(operation.Permission != nil && !validPermissions([]string{*operation.Permission}), path+".permission", "must be a valid permission")
	}
	i.check("contribute", atMost(len(i.Contribute), mostContributions, "contributions"))
	for index := range i.Contribute {
		contribution := &i.Contribute[index]
		path := fmt.Sprintf("contribute[%d]", index)
		i.refuse(!dotted(contribution.Point), path+".point", "must be dotted lowercase segments such as `dashboard.widget`")
		i.refuse(!isKey(contribution.Name, longestKey), path+".name", "must be a lowercase key")
		i.refuse(contribution.Timeout != nil && (*contribution.Timeout < 1 || *contribution.Timeout > LongestTimeout), path+".timeout_seconds",
			fmt.Sprintf("must be between 1 and %d", LongestTimeout))
		i.refuse(repeated(i.Contribute, index, func(known *Contribution) string { return known.Point + "\x00" + known.Name }), path+".name", "must be unique within its point")
	}
}

func (i *inspection) offered() {
	held := i.host.Holds(i.Manifest)
	for index := range i.Provides.Operations {
		owner := i.host.OperationOwner(i.Provides.Operations[index].Key)
		i.refuse(owner != "" && !slices.Contains(held, owner), fmt.Sprintf("provides.operations[%d].key", index), "is already provided by a built-in module")
	}
	for index := range i.Provides.Operations {
		i.refuse(i.host.OfOtherPlugins(i.Provides.Operations[index].Key), fmt.Sprintf("provides.operations[%d].key", index), "is already provided by another installed plugin")
	}
}

func (i *inspection) subscriptions() {
	for index, hook := range i.Hooks.Subscribe {
		path := fmt.Sprintf("hooks.subscribe[%d]", index)
		i.refuse(!slices.Contains(i.host.Hooks, hook.Hook) && i.DeclaredHook(hook.Hook) == nil, path+".hook",
			"must be a hook offered by this Aphel (see GET /api/v1/wasm-runtime/host-catalog)")
		i.refuse(len(hook.RecordTypes) == 0, path+".record_types", "must list at least one record type")
	}
}

package objects

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fields"
	fieldsettings "aphel/fields/settings"
	"aphel/module"
	"aphel/objects"
	"aphel/objects/settings"
	"aphel/portable"
	"aphel/tenant"
)

const (
	objectItem       = "custom_object"
	relationshipItem = "relationship"
	objectReference  = "objects.object"
)

var section = &portable.Section[portable.Objects]{
	Name: portable.ObjectsSection, Place: 10, Read: readSection, Check: checkSection, Steps: sectionSteps,
	Finish: func(ctx context.Context, tx *database.Tx, _ []portable.Step) error { return objects.Bump(ctx, tx) },
}

var sectionFragments = &configuration.FragmentLayout{
	Section: portable.ObjectsSection,
	Collections: []configuration.FragmentCollection{
		{Path: "objects", Kind: objectItem, Fields: []string{"key"}},
		{Path: "relationships", Kind: relationshipItem, Fields: []string{"key"}},
	},
}

func stored(ctx context.Context) ([]objects.Object, []objects.Relationship, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, nil, err
	}
	known, err := objects.List(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	related, err := objects.Relationships.Select(ctx, db, "ORDER BY created_at, id")
	return known, related, err
}

func readSection(ctx context.Context) (any, error) {
	known, related, err := stored(ctx)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	written := portable.Objects{Objects: []portable.Object{}, Relationships: []portable.Relationship{}}
	exported := map[string]bool{}
	for index := range known {
		object := &known[index]
		if !object.Active {
			continue
		}
		exported[object.RecordType()] = true
		entry := portable.Object{
			Key: object.Key, Singular: object.Singular, Plural: object.Plural, Description: object.Description, Icon: object.Icon, Color: object.Color, TitleKey: object.TitleKey,
		}
		if !object.Owned {
			entry.Owned = &object.Owned
		}
		written.Objects = append(written.Objects, entry)
	}
	for _, relationship := range related {
		if app.Custom(relationship.FromType) && !exported[relationship.FromType] || app.Custom(relationship.ToType) && !exported[relationship.ToType] {
			continue
		}
		written.Relationships = append(written.Relationships, portable.Relationship{
			Key: relationship.Key, InverseKey: relationship.InverseKey, FromType: relationship.FromType, ToType: relationship.ToType,
			Cardinality: string(relationship.Cardinality), FromLabel: relationship.FromLabel, ToLabel: relationship.ToLabel,
			Required: relationship.Required, OnDelete: string(relationship.OnDelete),
		})
	}
	if len(written.Objects) == 0 && len(written.Relationships) == 0 {
		return nil, nil
	}
	return written, nil
}

func checkLabel(issues *portable.Issues, path, written string) {
	text := strings.TrimSpace(written)
	if text == "" || utf8.RuneCountInString(text) > settings.LongestLabel {
		issues.Add(path, "invalid_label", fmt.Sprintf("must have between 1 and %d characters", settings.LongestLabel))
	}
}

func checkSection(ctx context.Context, _ *configuration.Package, declared portable.Objects, issues *portable.Issues) error {
	if len(declared.Objects) > settings.MostObjects {
		issues.Add("objects", "too_many_custom_objects", fmt.Sprintf("a package can have at most %d custom objects", settings.MostObjects))
	}
	if len(declared.Relationships) > settings.MostRelationships {
		issues.Add("relationships", "too_many_relationships", fmt.Sprintf("a package can have at most %d relationships", settings.MostRelationships))
	}
	known := map[string]bool{}
	for index := range declared.Objects {
		checkObject(issues, "objects."+strconv.Itoa(index), &declared.Objects[index], known)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	existing, err := objects.List(ctx, db)
	if err != nil {
		return err
	}
	for index := range existing {
		known[existing[index].RecordType()] = true
	}
	relates, err := relatable(ctx, known)
	if err != nil {
		return err
	}
	keys := map[string]bool{}
	for index := range declared.Relationships {
		checkRelationship(issues, "relationships."+strconv.Itoa(index), &declared.Relationships[index], keys, relates)
	}
	return nil
}

func checkObject(issues *portable.Issues, path string, object *portable.Object, declared map[string]bool) {
	switch kind := objects.Prefix + object.Key; {
	case !objects.ValidKey(object.Key):
		issues.Add(path+".key", configuration.CodeInvalidKey, "must have lowercase letters and single underscores, starting with a letter (max 40)")
	case declared[kind]:
		issues.Add(path+".key", configuration.CodeDuplicatedKey, "is declared more than once")
	default:
		declared[kind] = true
	}
	checkLabel(issues, path+".label_singular", object.Singular)
	checkLabel(issues, path+".label_plural", object.Plural)
	if object.Description != nil {
		if problem := settings.DescriptionProblem(*object.Description); problem != "" {
			issues.Add(path+".description", "invalid_description", problem)
		}
	}
	if _, problem := fieldsettings.Color(object.Color); problem != "" {
		issues.Add(path+".color", "invalid_color", "must be a color like #1f6feb")
	}
}

func checkRelationship(issues *portable.Issues, path string, written *portable.Relationship, keys map[string]bool, relates func(string) bool) {
	const keyShape = "must have lowercase letters, digits or underscores and start with a letter"
	if !settings.ValidRelationKey(written.Key) {
		issues.Add(path+".key", configuration.CodeInvalidKey, keyShape)
	}
	if !settings.ValidRelationKey(written.InverseKey) {
		issues.Add(path+".inverse_key", configuration.CodeInvalidKey, keyShape)
	}
	if keys[written.Key] {
		issues.Add(path+".key", configuration.CodeDuplicatedKey, "is declared more than once")
	}
	keys[written.Key] = true
	if written.FromType == written.ToType && written.Key == written.InverseKey {
		issues.Add(path+".inverse_key", configuration.CodeInvalidKey, "must differ from key when both sides are the same record type")
	}
	const unknownType = "must be an available record type or a custom object from the package or installation"
	if !relates(written.FromType) {
		issues.Add(path+".from_type", "unknown_record_type", unknownType)
	}
	if !relates(written.ToType) {
		issues.Add(path+".to_type", "unknown_record_type", unknownType)
	}
	if !objects.Cardinality(written.Cardinality).Known() {
		issues.Add(path+".cardinality", "invalid_cardinality", "must be one_to_one, one_to_many or many_to_many")
	}
	if !objects.OnDelete(written.OnDelete).Known() {
		issues.Add(path+".on_delete", "invalid_on_delete", "must be restrict or unlink")
	}
	checkLabel(issues, path+".from_label", written.FromLabel)
	checkLabel(issues, path+".to_label", written.ToLabel)
}

func objectSnapshot(object *objects.Object) configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "label_singular", Value: object.Singular}, {Name: "label_plural", Value: object.Plural}, {Name: "description", Value: object.Description},
		{Name: "icon", Value: object.Icon}, {Name: "color", Value: object.Color}, {Name: "owner_enabled", Value: object.Owned}, {Name: "active", Value: object.Active},
	}
}

func relationshipSnapshot(relationship *objects.Relationship) configuration.Snapshot {
	return configuration.Snapshot{
		{Name: "from_label", Value: relationship.FromLabel}, {Name: "to_label", Value: relationship.ToLabel},
		{Name: "required", Value: relationship.Required}, {Name: "on_delete", Value: string(relationship.OnDelete)},
	}
}

func onto(entry *portable.Object, object objects.Object) *objects.Object {
	object.Singular, object.Plural = strings.TrimSpace(entry.Singular), strings.TrimSpace(entry.Plural)
	object.Description, object.Icon, object.Color = nil, nil, nil
	if entry.Description != nil && strings.TrimSpace(*entry.Description) != "" {
		tidy := strings.TrimSpace(*entry.Description)
		object.Description = &tidy
	}
	if entry.Icon != nil && strings.TrimSpace(*entry.Icon) != "" {
		object.Icon = entry.Icon
	}
	object.Color, _ = fieldsettings.Color(entry.Color)
	object.Owned, object.Active = entry.HasOwner(), true
	return &object
}

func sectionSteps(ctx context.Context, whole *configuration.Package, declared portable.Objects, at time.Time) ([]portable.Step, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	known, related, err := stored(ctx)
	if err != nil {
		return nil, err
	}
	titled := map[string]bool{}
	for _, field := range portable.Fields(whole) {
		titled[field.RecordType] = titled[field.RecordType] || field.Key == objects.DefaultTitleKey
	}
	position := -1
	for index := range known {
		position = max(position, known[index].Position)
	}
	var steps []portable.Step
	for index := range declared.Objects {
		entry := &declared.Objects[index]
		place := slices.IndexFunc(known, func(object objects.Object) bool { return object.Key == entry.Key })
		if place >= 0 {
			step, err := revisedObject(ctx, entry, &known[place], at)
			if err != nil {
				return nil, err
			}
			steps = append(steps, step)
			continue
		}
		position++
		created := onto(entry, objects.Object{ID: clock.NewID(), Key: entry.Key, TitleKey: objects.DefaultTitleKey, Position: position, CreatedBy: &scope.UserID})
		steps = append(steps, newObject(created, !titled[created.RecordType()], at))
	}
	relationships, err := relationshipSteps(ctx, whole, declared.Relationships, related, at)
	return append(steps, relationships...), err
}

func newObject(created *objects.Object, titled bool, at time.Time) portable.Step {
	item := configuration.NewItem(portable.ObjectsSection, objectItem, created.Key, created.Plural)
	return portable.Step{Item: item.Created(configuration.Diff(nil, objectSnapshot(created))), Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
		run.Applied.Resolve(objectReference, created.Key, created.ID)
		fields.Founding(tx, created.RecordType())
		return settings.CreateIn(ctx, tx, created, titled, at)
	}}
}

func revisedObject(ctx context.Context, entry *portable.Object, current *objects.Object, at time.Time) (portable.Step, error) {
	updated, titleField := onto(entry, *current), ""
	if entry.TitleKey != current.TitleKey {
		definitions, err := fields.Definitions(ctx, current.RecordType())
		if err != nil {
			return portable.Step{}, err
		}
		for index := range definitions {
			if definitions[index].Key == entry.TitleKey && settings.Titles(&definitions[index]) {
				updated.TitleKey, titleField = entry.TitleKey, definitions[index].ID
			}
		}
	}
	changes := configuration.Diff(objectSnapshot(current), objectSnapshot(updated))
	if updated.TitleKey != current.TitleKey {
		changes = append(changes, configuration.Change{Property: "title_field_key", Current: current.TitleKey, Proposed: updated.TitleKey})
	}
	item := configuration.NewItem(portable.ObjectsSection, objectItem, entry.Key, strings.TrimSpace(entry.Plural))
	return portable.Step{Item: item.Compared(changes), Write: func(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
		run.Applied.Resolve(objectReference, updated.Key, updated.ID)
		return settings.UpdateIn(ctx, tx, updated, titleField, at)
	}}, nil
}

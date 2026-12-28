package tagging

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/contracts/tagging"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
)

const (
	sectionKey      = "tags"
	sectionTagKind  = "tag"
	mostPackageTags = 200
)

type packageTag struct {
	_           payload.Strict
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Color       string   `json:"color"`
	RecordTypes []string `json:"record_types,default,omitempty"`
}

type plannedTag struct {
	item  configuration.Item
	tag   Tag
	isNew bool
}

type section struct{}

func (section) Key() string { return sectionKey }

func (section) Order() int { return 100 }

func keyedTags(ctx context.Context, general bool) ([]Tag, []configuration.Keyed, error) {
	stored, err := tagsByAge(ctx, general)
	if err != nil {
		return nil, nil, err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	known, err := keys.Keys(ctx, tagging.TagReference)
	if err != nil {
		return nil, nil, err
	}
	named := make([]configuration.Named, len(stored))
	for index := range stored {
		named[index] = configuration.Named{ID: stored[index].ID, Name: stored[index].Name}
	}
	return stored, configuration.AssignKeys(named, known), nil
}

func (section) Export(ctx context.Context) (any, error) {
	stored, keyed, err := keyedTags(ctx, true)
	written := make([]packageTag, len(stored))
	for index, tag := range stored {
		written[index] = packageTag{Key: keyed[index].Key, Name: tag.Name, Color: tag.Color, RecordTypes: tag.RecordTypes}
	}
	return written, err
}

func (section) Validate(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Issue, error) {
	written, issue := configuration.ParseSection[[]packageTag](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	var issues []configuration.Issue
	refuse := func(path, code, message string) {
		issues = append(issues, configuration.Issue{Path: path, Code: code, Message: message})
	}
	if len(written) > mostPackageTags {
		refuse("", "too_many_tags", "a package can have at most 200 tags")
	}
	keys, names := map[string]bool{}, map[string]bool{}
	for index, tag := range written {
		at := strconv.Itoa(index)
		issues = append(issues, configuration.CheckKey(tag.Key, at+".key", keys)...)
		name, problem := tidyName(tag.Name, longestName)
		switch folded := strings.ToLower(name); {
		case problem != "":
			refuse(at+".name", "invalid_name", problem)
		case names[folded]:
			refuse(at+".name", "duplicated_name", "is declared more than once")
		default:
			names[folded] = true
		}
		if _, problem := tidyColor(tag.Color); problem != "" {
			refuse(at+".color", "invalid_color", problem)
		}
		for position, kind := range tag.RecordTypes {
			if _, err := checkTaggable(ctx, kind); err != nil {
				refuse(fmt.Sprintf("%s.record_types.%d", at, position), "invalid_record_type", "must be a taggable record type")
			}
		}
	}
	return issues, nil
}

func (t *Tag) snapshot() configuration.Snapshot {
	return configuration.Snapshot{{Name: "name", Value: t.Name}, {Name: "color", Value: t.Color}, {Name: "record_types", Value: t.RecordTypes}}
}

func (p packageTag) onto(ctx context.Context, tag Tag) Tag {
	tag.Name, tag.Color, tag.RecordTypes = p.Name, p.Color, []string{}
	if name, problem := tidyName(p.Name, longestName); problem == "" {
		tag.Name = name
	}
	if color, problem := tidyColor(p.Color); problem == "" {
		tag.Color = color
	}
	for _, written := range p.RecordTypes {
		if kind, err := checkTaggable(ctx, written); err == nil && !slices.Contains(tag.RecordTypes, kind) {
			tag.RecordTypes = append(tag.RecordTypes, kind)
		}
	}
	return tag
}

func unusedSlug(name string, used map[string]bool) *string {
	base := slugOf(name)
	slug := base
	for attempt := 2; used[slug]; attempt++ {
		if attempt > mostSlugAttempts {
			return nil
		}
		slug = base + "-" + strconv.Itoa(attempt)
	}
	used[slug] = true
	return &slug
}

func reconcile(ctx context.Context, content any, at time.Time) ([]plannedTag, error) {
	written, issue := configuration.ParseSection[[]packageTag](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	stored, keyed, err := keyedTags(ctx, true)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	general, err := findVocabularyKey(ctx, generalVocabulary)
	if err != nil {
		return nil, err
	}
	if general == nil {
		return nil, fault.New(fault.Internal, "", "the general vocabulary is missing")
	}
	used := map[string]bool{}
	for _, tag := range stored {
		if tag.Slug != nil {
			used[*tag.Slug] = true
		}
	}
	plans := make([]plannedTag, len(written))
	for index, entry := range written {
		planned := entry.onto(ctx, Tag{ID: clock.NewID(), VocabularyID: general.ID, CreatedBy: &scope.UserID})
		position := slices.IndexFunc(keyed, func(known configuration.Keyed) bool { return known.Key == entry.Key })
		isNew := position < 0
		changes := planned.snapshot().New()
		if !isNew {
			planned = entry.onto(ctx, stored[position])
			changes = configuration.Diff(stored[position].snapshot(), planned.snapshot())
		}
		tags.Table.Touch(&planned, at, isNew)
		item := configuration.NewItem(sectionKey, sectionTagKind, entry.Key, planned.Name)
		taken := slices.ContainsFunc(stored, func(tag Tag) bool {
			return (isNew || tag.ID != planned.ID) && strings.EqualFold(tag.Name, planned.Name)
		})
		switch {
		case taken && (isNew || planned.Name != stored[position].Name):
			item = item.Conflicting(changes, CodeNameTaken, "the organization already has another tag named "+planned.Name, false)
		case isNew:
			planned.Slug = unusedSlug(planned.Name, used)
			item = item.Created(changes)
		default:
			item = item.Compared(changes)
		}
		plans[index] = plannedTag{item, planned, isNew}
	}
	return plans, nil
}

func (section) Plan(ctx context.Context, _ *configuration.Package, content any) ([]configuration.Item, error) {
	plans, err := reconcile(ctx, content, time.Unix(0, 0))
	items := make([]configuration.Item, len(plans))
	for index := range plans {
		items[index] = plans[index].item
	}
	return items, err
}

func (section) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	plans, err := reconcile(ctx, run.Content, run.Applied.At)
	if err != nil {
		return err
	}
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return err
	}
	for index := range plans {
		plan := &plans[index]
		executes := run.Decisions.Executes(&plan.item)
		switch {
		case !executes && plan.item.Action != configuration.Unchanged:
			continue
		case plan.isNew:
			err = tags.Table.Insert(ctx, tx, &plan.tag)
		case executes:
			err = tags.Table.Update(ctx, tx, &plan.tag)
		}
		if err != nil {
			return err
		}
		if err := keys.Assign(ctx, tx, tagging.TagReference, plan.tag.ID, plan.item.Key); err != nil {
			return err
		}
		run.Applied.Resolve(tagging.TagReference, plan.item.Key, plan.tag.ID)
	}
	return nil
}

func referenceKeys(ctx context.Context) (map[string]string, error) {
	_, keyed, err := keyedTags(ctx, false)
	keys := make(map[string]string, len(keyed))
	for _, known := range keyed {
		keys[known.ID] = known.Key
	}
	return keys, err
}

func packageKeys(whole *configuration.Package) []string {
	written, _ := configuration.ParseSection[[]packageTag](whole.Sections[sectionKey])
	keys := make([]string, len(written))
	for index, tag := range written {
		keys[index] = tag.Key
	}
	return keys
}

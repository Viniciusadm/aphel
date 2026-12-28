package tasks

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/tasks"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/payload"
	"aphel/table"
	"aphel/tenant"
	"aphel/text"
)

const (
	codeKeyTaken   = "activity_type_key_taken"
	usualTypeKey   = "task"
	mostTypes      = 100
	longestName    = 140
	longestTypeKey = 64
	longestBase    = 48
	refusedType    = "invalid activity type"
	reordered      = "activity_type.reordered"
)

type activityType struct {
	ID        string       `db:"id,key" json:"id"`
	Key       string       `db:"key,audit,fixed" json:"key"`
	Name      string       `db:"name,audit" json:"name"`
	Icon      *string      `db:"icon,audit" json:"icon"`
	Color     *string      `db:"color,audit" json:"color"`
	System    bool         `db:"is_system,fixed" json:"is_system"`
	Active    bool         `db:"is_active,audit" json:"is_active"`
	Position  int          `db:"position,fixed" json:"position"`
	CreatedAt clock.Moment `db:"created_at" json:"created_at"`
	UpdatedAt clock.Moment `db:"updated_at" json:"updated_at"`
}

var activityTypes = table.New[activityType]("task_types")

var typeResource = &crud.Resource[activityType]{
	Table: activityTypes, Type: typeKind, Event: "activity_type",
	Payload: func(one *activityType) any {
		return map[string]any{"key": one.Key, "name": one.Name, "icon": one.Icon, "color": one.Color, "is_active": one.Active}
	},
}

type createTypeRequest struct {
	_     payload.Strict
	Key   *string `json:"key"`
	Name  string  `json:"name"`
	Icon  *string `json:"icon"`
	Color *string `json:"color"`
}

type updateTypeRequest struct {
	_     payload.Strict
	Name  *string                  `json:"name"`
	Icon  payload.Optional[string] `json:"icon"`
	Color payload.Optional[string] `json:"color"`
}

type orderRequest struct {
	_   payload.Strict
	IDs []string `json:"ids"`
}

var (
	iconShape  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	colorShape = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
)

func typeNotFound() error {
	return fault.New(fault.NotFound, "activity_type_not_found", typeMissing)
}

func readsTypes(ctx context.Context) error {
	if access.Require(ctx, access.SettingsManage) == nil {
		return nil
	}
	return access.Require(ctx, crm.ReadTasks)
}

func tidyName(written string) (name, problem string) {
	switch name = strings.TrimSpace(written); {
	case name == "":
		return "", "must not be empty"
	case utf8.RuneCountInString(name) > longestName:
		return "", "must have at most 140 characters"
	}
	return name, ""
}

func tidyIcon(written string) (icon, problem string) {
	if icon = strings.TrimSpace(written); !iconShape.MatchString(icon) {
		return "", "must be an icon name in kebab case"
	}
	return icon, ""
}

func tidyColor(written string) (color, problem string) {
	if color = strings.TrimSpace(written); !colorShape.MatchString(color) {
		return "", "must be a hex color such as #1f6feb"
	}
	return strings.ToLower(color), ""
}

func tidyKey(written string) (key, problem string) {
	if key = strings.TrimSpace(written); !field.Identifier(key, longestTypeKey) {
		return "", "must be lowercase letters, digits or single underscores and start with a letter"
	}
	return key, ""
}

func chosenText(written *string, name string, tidy func(string) (string, string), problems *fault.Problems) *string {
	if !present(written) {
		return nil
	}
	found, problem := tidy(*written)
	if problem != "" {
		problems.Check(name, problem)
		return nil
	}
	return &found
}

func keyFromName(name string) string {
	var built strings.Builder
	for _, letter := range text.Plain(name) {
		switch {
		case letter >= 'a' && letter <= 'z' || letter >= '0' && letter <= '9':
			built.WriteRune(letter)
		case built.Len() > 0 && !strings.HasSuffix(built.String(), "_"):
			built.WriteByte('_')
		}
	}
	key := strings.TrimRight(built.String(), "_")
	key = strings.TrimRight(key[:min(len(key), longestBase)], "_")
	switch {
	case key == "":
		return "activity_type"
	case key[0] >= '0' && key[0] <= '9':
		return "type_" + key
	}
	return key
}

func usualType(ctx context.Context, q database.Querier) (*activityType, error) {
	found, err := findTypes(ctx, q, false)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	place := slices.IndexFunc(found, func(one activityType) bool { return one.Key == usualTypeKey })
	return &found[max(place, 0)], nil
}

func listTypes(ctx context.Context, withInactive bool) ([]activityType, error) {
	if err := readsTypes(ctx); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return findTypes(ctx, db, withInactive)
}

func searchTypes(ctx context.Context, wanted typeQuery) ([]activityType, error) {
	found, err := listTypes(ctx, wanted.WithInactive != nil && *wanted.WithInactive)
	needle := strings.ToLower(filled(wanted.Search))
	return slices.DeleteFunc(found, func(one activityType) bool {
		return !strings.Contains(strings.ToLower(one.Name), needle) && !strings.Contains(strings.ToLower(one.Key), needle)
	}), err
}

func findType(ctx context.Context, written string) (*activityType, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, typeNotFound()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := activityTypes.Find(ctx, db, id)
	if err == nil && found == nil {
		err = typeNotFound()
	}
	return found, err
}

func getType(ctx context.Context, id string) (*activityType, error) {
	if err := readsTypes(ctx); err != nil {
		return nil, err
	}
	return findType(ctx, id)
}

func managed(ctx context.Context) ([]activityType, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return findTypes(ctx, db, true)
}

func createType(ctx context.Context, request createTypeRequest) (*activityType, error) {
	known, err := managed(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	created := &activityType{ID: clock.NewID(), Active: true}
	var problem string
	created.Name, problem = tidyName(request.Name)
	problems.Check("name", problem)
	key := chosenText(request.Key, "key", tidyKey, &problems)
	created.Icon = chosenText(request.Icon, "icon", tidyIcon, &problems)
	created.Color = chosenText(request.Color, "color", tidyColor, &problems)
	if err := problems.Failure(refusedType); err != nil {
		return nil, err
	}
	if len(known) >= mostTypes {
		return nil, fault.Field(refusedType, "name", "an organization can have at most 100 activity types")
	}
	taken := map[string]bool{}
	for index := range known {
		taken[known[index].Key] = true
		created.Position = max(created.Position, known[index].Position+1)
	}
	if key != nil {
		if created.Key = *key; taken[*key] {
			return nil, fault.New(fault.Conflict, codeKeyTaken, "another activity type already uses this key")
		}
	} else {
		base := keyFromName(created.Name)
		created.Key = base
		for suffix := 2; taken[created.Key]; suffix++ {
			created.Key = base + "_" + strconv.Itoa(suffix)
		}
	}
	return created, keyTaken(typeResource.Create(ctx, created))
}

func updateType(ctx context.Context, id string, request updateTypeRequest, expected *time.Time) (*activityType, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := findType(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := typeResource.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	var problems fault.Problems
	updated := *current
	if request.Name != nil {
		name, problem := tidyName(*request.Name)
		updated.Name = name
		problems.Check("name", problem)
	}
	if request.Icon.Set {
		updated.Icon = chosenText(request.Icon.Value, "icon", tidyIcon, &problems)
	}
	if request.Color.Set {
		updated.Color = chosenText(request.Color.Value, "color", tidyColor, &problems)
	}
	if err := problems.Failure(refusedType); err != nil {
		return nil, err
	}
	if len(activityTypes.Changes(current, &updated)) == 0 {
		return current, nil
	}
	return &updated, typeResource.Update(ctx, current, &updated)
}

func setTypeActive(ctx context.Context, id string, active bool) (*activityType, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := findType(ctx, id)
	if err != nil || current.Active == active {
		return current, err
	}
	verb := "activated"
	if !active {
		verb = "deactivated"
		remaining, err := listTypes(ctx, false)
		if err != nil {
			return nil, err
		}
		if len(remaining) <= 1 {
			return nil, fault.New(fault.Conflict, "last_active_activity_type", "the organization needs at least one active activity type")
		}
	}
	updated := *current
	updated.Active = active
	activityTypes.Touch(&updated, clock.Now(), false)
	return &updated, typeResource.Act(ctx, verb, &updated, activityTypes.Changes(current, &updated), activityTypes.Update)
}

func reorderTypes(ctx context.Context, written []string) ([]activityType, error) {
	known, err := managed(ctx)
	if err != nil {
		return nil, err
	}
	previous, next := make([]string, len(known)), make([]string, len(written))
	for index := range known {
		previous[index] = known[index].ID
	}
	for index, id := range written {
		next[index], _ = clock.ParseID(id)
	}
	if !slices.Equal(slices.Sorted(slices.Values(previous)), slices.Sorted(slices.Values(next))) {
		return nil, fault.Field("invalid order", "ids", "must list every activity type of the organization exactly once")
	}
	if slices.Equal(previous, next) {
		return known, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveTypeOrder(ctx, tx, next); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Type: reordered, Payload: map[string]any{"ids": next}, Changes: []change.Field{{Field: "order", Old: previous, New: next}},
		})
	})
	if err != nil {
		return nil, err
	}
	return findTypes(ctx, db, true)
}

func (t *activityType) shared() tasks.Type {
	return tasks.Type{
		ID: t.ID, Key: t.Key, Name: t.Name, Icon: t.Icon, Color: t.Color, System: t.System, Active: t.Active, Position: t.Position,
		CreatedAt: t.CreatedAt.Time, UpdatedAt: t.UpdatedAt.Time,
	}
}

package favorites

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/favorites"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	codeNotFound       = "favorite_not_found"
	codeTargetNotFound = "favorite_target_not_found"
	codeExists         = "favorite_already_exists"
	codeLimit          = "favorite_limit_reached"
	codeUnsupported    = "unsupported_record_type"

	mostFavorites = 50
	refused       = "invalid favorite"
)

type target struct {
	kind       favorites.Kind
	recordType string
	id         string
}

func missingTarget() error {
	return fault.New(fault.NotFound, codeTargetNotFound, "the record or view does not exist or is not visible")
}

func alreadyThere() error {
	return fault.New(fault.Conflict, codeExists, "this item is already a favorite")
}

func (s *stored) shown(title *string) favorites.Favorite {
	answer := favorites.Favorite{
		ID: s.id, Type: s.kind, RecordType: s.recordType, Title: title, Available: title != nil, Position: s.position, CreatedAt: clock.Millis(s.createdAt),
	}
	if s.kind == favorites.Record {
		answer.RecordID = &s.target.id
	} else {
		answer.ViewID = &s.target.id
	}
	return answer
}

func list(ctx context.Context) ([]favorites.Favorite, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := findAll(ctx, scope.UserID)
	if err != nil {
		return nil, err
	}
	ids := map[string][]string{}
	var views []string
	for _, one := range found {
		if one.kind == favorites.Record {
			ids[one.recordType] = append(ids[one.recordType], one.target.id)
		} else {
			views = append(views, one.target.id)
		}
	}
	titles := map[target]string{}
	for kind, wanted := range ids {
		labels, err := records.Labels(ctx, kind, wanted)
		if err != nil {
			return nil, err
		}
		for id, label := range labels {
			titles[target{favorites.Record, kind, id}] = titleOf(label, id)
		}
	}
	saved, err := visibleViews(ctx, views)
	if err != nil {
		return nil, err
	}
	for id, view := range saved {
		if readable(ctx, view.RecordType) == nil {
			titles[target{favorites.Saved, view.RecordType, id}] = view.Name
		}
	}
	shown := make([]favorites.Favorite, len(found))
	for index := range found {
		var title *string
		if written, visible := titles[found[index].target]; visible {
			title = &written
		}
		shown[index] = found[index].shown(title)
	}
	return shown, nil
}

func titleOf(label records.Label, id string) string {
	if title := label.Display(); title != nil && strings.TrimSpace(*title) != "" {
		return *title
	}
	return id
}

func readable(ctx context.Context, kind string) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	entity := registry.Find(kind)
	if entity == nil {
		return missingTarget()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	_, err = scope.Visible(entity.Read)
	return err
}

func visibleViews(ctx context.Context, ids []string) (map[string]favorites.View, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	sources, err := module.Extensions[favorites.ViewSource](ctx)
	if err != nil || len(sources) == 0 {
		return nil, err
	}
	if len(sources) > 1 {
		return nil, fault.New(fault.Configuration, "", "duplicate saved-view favorite source")
	}
	found, err := sources[0](ctx, ids)
	for id := range found {
		if !slices.Contains(ids, id) {
			return nil, fault.New(fault.Configuration, "", "favorite source returned an unrequested target")
		}
	}
	return found, err
}

func requiredID(written *string, name string) (string, error) {
	if written == nil || strings.TrimSpace(*written) == "" {
		return "", fault.Field(refused, name, "is required")
	}
	id, valid := clock.ParseID(*written)
	if !valid {
		return "", fault.Field(refused, name, "must be a valid id")
	}
	return id, nil
}

func add(ctx context.Context, wanted favorites.New) (*favorites.Favorite, error) {
	resolve := recordTarget
	if wanted.Type == favorites.Saved {
		resolve = viewTarget
	}
	chosen, title, err := resolve(ctx, wanted)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	favorite := stored{target: chosen, id: clock.NewID(), createdAt: clock.Now()}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		existing, err := lockAll(ctx, tx, scope.UserID)
		if err != nil {
			return err
		}
		for _, known := range existing {
			if known.target == chosen {
				return alreadyThere()
			}
			favorite.position = max(favorite.position, known.position+1)
		}
		if len(existing) >= mostFavorites {
			return fault.New(fault.Conflict, codeLimit, fmt.Sprintf("at most %d favorites are allowed", mostFavorites))
		}
		return insert(ctx, tx, scope.UserID, &favorite)
	})
	if err != nil {
		return nil, err
	}
	shown := favorite.shown(&title)
	return &shown, nil
}

func recordTarget(ctx context.Context, wanted favorites.New) (chosen target, title string, err error) {
	if wanted.RecordType == nil || strings.TrimSpace(*wanted.RecordType) == "" {
		return chosen, "", fault.Field(refused, "record_type", "is required")
	}
	kind := strings.TrimSpace(*wanted.RecordType)
	unsupported := fault.New(fault.Validation, codeUnsupported, "records of type "+kind+" cannot be favorites")
	registry, err := module.Registry(ctx)
	if err != nil {
		return chosen, "", err
	}
	entity := registry.Find(kind)
	if entity == nil && !record.ValidType(kind) {
		return chosen, "", unsupported
	}
	id, err := requiredID(wanted.RecordID, "record_id")
	if err != nil {
		return chosen, "", err
	}
	if entity == nil {
		return chosen, "", unsupported
	}
	if err := readable(ctx, entity.Type); err != nil {
		return chosen, "", err
	}
	labels, err := records.Labels(ctx, entity.Type, []string{id})
	if err != nil {
		return chosen, "", err
	}
	label, visible := labels[id]
	if !visible {
		return chosen, "", missingTarget()
	}
	return target{favorites.Record, entity.Type, id}, titleOf(label, id), nil
}

func viewTarget(ctx context.Context, wanted favorites.New) (chosen target, title string, err error) {
	id, err := requiredID(wanted.ViewID, "view_id")
	if err != nil {
		return chosen, "", err
	}
	views, err := visibleViews(ctx, []string{id})
	if err != nil {
		return chosen, "", err
	}
	view, visible := views[id]
	if !visible {
		return chosen, "", missingTarget()
	}
	return target{favorites.Saved, view.RecordType, id}, view.Name, readable(ctx, view.RecordType)
}

func remove(ctx context.Context, written string) error {
	missing := fault.New(fault.NotFound, codeNotFound, "favorite not found")
	id, valid := clock.ParseID(written)
	if !valid {
		return missing
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	removed, err := deleteOne(ctx, scope.UserID, id)
	if err == nil && !removed {
		return missing
	}
	return err
}

func reorder(ctx context.Context, written []string) ([]favorites.Favorite, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	invalid := fault.Field("invalid order", "ids", "must list every favorite of the user exactly once")
	ordered := make([]string, len(written))
	for index, text := range written {
		id, valid := clock.ParseID(text)
		if !valid || slices.Contains(ordered[:index], id) {
			return nil, invalid
		}
		ordered[index] = id
	}
	existing, err := findAll(ctx, scope.UserID)
	if err != nil {
		return nil, err
	}
	current := make([]string, len(existing))
	for index := range existing {
		current[index] = existing[index].id
	}
	if len(current) != len(ordered) || slices.ContainsFunc(current, func(id string) bool { return !slices.Contains(ordered, id) }) {
		return nil, invalid
	}
	if !slices.Equal(current, ordered) {
		if err := savePositions(ctx, scope.UserID, ordered); err != nil {
			return nil, err
		}
	}
	return list(ctx)
}

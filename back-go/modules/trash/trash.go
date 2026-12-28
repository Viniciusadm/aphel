package trash

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/party"
	"aphel/contracts/trash"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/organization"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	codeNotFound    = "trash_item_not_found"
	settingsUpdated = "trash.settings_updated"
	purgeKind       = "trash.purge"

	usualDays     = 30
	fewestDays    = 1
	mostDays      = 365
	purgedAtOnce  = 200
	longestSearch = 100
)

type owner struct {
	ID   string  `json:"id"`
	Name *string `json:"display_name"`
}

type item struct {
	RecordType string        `json:"record_type"`
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Subtitle   *string       `json:"subtitle"`
	Owner      *owner        `json:"owner"`
	DeletedAt  clock.Moment  `json:"deleted_at"`
	ExpiresAt  *clock.Moment `json:"expires_at"`
}

type settings struct {
	RetentionDays uint32 `json:"retention_days"`
}

type kind struct {
	RecordType string `json:"record_type"`
	Label      string `json:"label"`
	Custom     bool   `json:"custom"`
}

type source struct {
	entity    *record.Entity
	title     string
	subtitles []string
	visible   access.Visibility
	hiding    []trash.Exclusion
}

func missing() error {
	return fault.New(fault.NotFound, codeNotFound, "the record is not in the trash")
}

func titleColumn(entity *record.Entity) string {
	if known := entity.Field(entity.Title); known != nil {
		return known.StoredIn()
	}
	return ""
}

func trashable(entity *record.Entity) bool {
	return entity != nil && entity.DeletedColumn != "" && titleColumn(entity) != ""
}

func deletion(entity *record.Entity) access.Permission {
	for _, permission := range []access.Permission{entity.Action("delete"), entity.Update} {
		if permission != "" {
			return permission
		}
	}
	return entity.Read
}

func whole(entity *record.Entity) source {
	return source{entity: entity, title: titleColumn(entity), visible: access.Visibility{Reach: access.Organization}}
}

func visibilityOf(scope *access.Scope, entity *record.Entity) (access.Visibility, error) {
	read, err := scope.Visible(entity.Read)
	if err != nil || scope.Has(access.SettingsManage) {
		return read, err
	}
	return scope.Visible(deletion(entity))
}

func readable(ctx context.Context) (found []source, err error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	for _, entity := range registry.All() {
		if !trashable(entity) {
			continue
		}
		if visible, err := visibilityOf(scope, entity); err == nil {
			known := whole(entity)
			known.visible = visible
			found = append(found, known)
		}
	}
	return found, nil
}

func entityOf(ctx context.Context, written string) (*record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	if entity := registry.Find(strings.TrimSpace(written)); trashable(entity) {
		return entity, nil
	}
	return nil, fault.Field("invalid record type", "record_type", "is not a record type with a trash")
}

func (s *source) describe(ctx context.Context) error {
	var candidates []string
	if points, declared := party.PointsOf(s.entity); declared {
		candidates = points.Every()
	}
	if len(candidates) == 0 {
		for _, alias := range s.entity.Aliases {
			candidates = append(candidates, alias.Column)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	set, err := fields.Visible(ctx, s.entity)
	if err != nil {
		return err
	}
	for _, column := range candidates {
		index := slices.IndexFunc(s.entity.Fields, func(known record.Field) bool { return known.StoredIn() == column })
		if index >= 0 && s.entity.Fields[index].Computed == "" && set.Active(s.entity.Fields[index].Key) != nil {
			s.subtitles = append(s.subtitles, column)
		}
	}
	return nil
}

func refused() error {
	return fault.New(fault.Forbidden, access.CodePermissionDenied, "you are not allowed to change this record")
}

func list(ctx context.Context, wanted listQuery, page httpapi.Page) ([]item, int, error) {
	var sources []source
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	if written := httpapi.Trimmed(wanted.RecordType); written == "" {
		if sources, err = readable(ctx); err != nil {
			return nil, 0, err
		}
	} else {
		entity, err := entityOf(ctx, written)
		if err != nil {
			return nil, 0, err
		}
		known := whole(entity)
		if known.visible, err = visibilityOf(scope, entity); err != nil {
			return nil, 0, refused()
		}
		sources = []source{known}
	}
	hiding, err := module.Extensions[trash.Exclusion](ctx)
	if err != nil {
		return nil, 0, err
	}
	for index := range sources {
		sources[index].hiding = hiding
		if err := sources[index].describe(ctx); err != nil {
			return nil, 0, err
		}
	}
	search := []rune(httpapi.Trimmed(wanted.Search))
	days, err := retention(ctx)
	if err != nil || len(sources) == 0 {
		return nil, 0, err
	}
	found, total, err := discarded(ctx, scope, sources, string(search[:min(len(search), longestSearch)]), page)
	for index := range found {
		found[index].ExpiresAt = &clock.Moment{Time: found[index].DeletedAt.AddDate(0, 0, int(days))}
	}
	return found, total, err
}

func kinds(ctx context.Context) ([]kind, error) {
	sources, err := readable(ctx)
	if err != nil {
		return nil, err
	}
	found := make([]kind, len(sources))
	for index := range sources {
		entity := sources[index].entity
		found[index] = kind{RecordType: entity.Type, Label: entity.PluralLabels().Text(), Custom: entity.Custom != nil}
	}
	return found, nil
}

func load(ctx context.Context, kind, written string) (*record.Entity, *item, error) {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return nil, nil, err
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, nil, missing()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	known := whole(entity)
	if known.visible, err = scope.Visible(entity.Read); err != nil {
		return nil, nil, err
	}
	if known.hiding, err = module.Extensions[trash.Exclusion](ctx); err != nil {
		return nil, nil, err
	}
	found, err := known.find(ctx, scope, id)
	if err == nil && found == nil {
		err = missing()
	}
	if err != nil {
		return nil, nil, err
	}
	if known.visible, err = scope.Visible(deletion(entity)); err != nil {
		return nil, nil, err
	}
	if known.visible.Reach != access.Organization {
		deletable, err := known.find(ctx, scope, id)
		if err == nil && deletable == nil {
			err = refused()
		}
		if err != nil {
			return nil, nil, err
		}
	}
	return entity, found, nil
}

func restore(ctx context.Context, kind, id string) (*item, error) {
	entity, found, err := load(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	subject := entity.Ref(found.ID)
	changes := []change.Field{{Field: "deleted_at", Old: clock.Micros(found.DeletedAt.Time)}}
	write := &record.Write{Entity: entity, Record: subject, Mode: record.Updating, Changes: changes, Values: record.Values{}}
	return found, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		restored, err := records.Restore(ctx, tx, entity, found.ID)
		if err != nil {
			return err
		}
		if !restored {
			return missing()
		}
		if err := records.Validate(ctx, tx, write, nil); err != nil {
			return err
		}
		if err := records.Restored(ctx, tx, entity, subject); err != nil {
			return err
		}
		if err := records.Saved(ctx, tx, write); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{Record: &subject, Type: entity.Type + ".restored", Payload: map[string]any{"name": found.Title}, Changes: changes})
	})
}

func purge(ctx context.Context, kind, id string) error {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return err
	}
	entity, found, err := load(ctx, kind, id)
	if err != nil {
		return err
	}
	return found.purge(ctx, entity)
}

func (i *item) purge(ctx context.Context, entity *record.Entity) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	subject := entity.Ref(i.ID)
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := records.Purged(ctx, tx, entity, subject); err != nil {
			return err
		}
		purged, err := records.Purge(ctx, tx, entity, i.ID)
		if err != nil {
			return err
		}
		if !purged {
			return missing()
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &subject, Type: entity.Type + ".purged",
			Payload: map[string]any{"name": i.Title, "deleted_at": clock.Micros(i.DeletedAt.Time)},
			Changes: []change.Field{{Field: "record", Old: map[string]any{"name": i.Title}}},
		})
	})
}

func current(ctx context.Context) (*settings, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	days, err := retention(ctx)
	return &settings{RetentionDays: days}, err
}

func replaceSettings(ctx context.Context, wanted settings) (*settings, error) {
	before, err := current(ctx)
	if err != nil {
		return nil, err
	}
	if wanted.RetentionDays < fewestDays || wanted.RetentionDays > mostDays {
		return nil, fault.Field("invalid trash settings", "retention_days", fmt.Sprintf("must be between %d and %d", fewestDays, mostDays))
	}
	if before.RetentionDays == wanted.RetentionDays {
		return before, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return &wanted, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := keepFor(ctx, tx, wanted.RetentionDays); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: organization.Ref(), Type: settingsUpdated, Payload: map[string]any{"retention_days": wanted.RetentionDays},
			Changes: []change.Field{{Field: "retention_days", Old: before.RetentionDays, New: wanted.RetentionDays}},
		})
	})
}

func purgeExpired(ctx context.Context, _ jobs.Reserved) error {
	ctx = access.With(ctx, access.System())
	days, err := retention(ctx)
	if err != nil {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	before, purged := clock.Now().AddDate(0, 0, -int(days)), 0
	for _, entity := range registry.All() {
		if !trashable(entity) {
			continue
		}
		count, err := purgeKindBefore(ctx, entity, before)
		if err != nil {
			return err
		}
		purged += count
	}
	slog.InfoContext(ctx, "trash purge finished", "purged", purged)
	return nil
}

func purgeKindBefore(ctx context.Context, entity *record.Entity, before time.Time) (purged int, err error) {
	scope, err := access.From(ctx)
	if err != nil {
		return 0, err
	}
	known := whole(entity)
	var failed []string
	for {
		ids, err := known.expired(ctx, before, failed)
		if err != nil {
			return purged, err
		}
		progressed := false
		for _, id := range ids {
			found, err := known.find(ctx, scope, id)
			if err != nil {
				return purged, err
			}
			if found == nil {
				continue
			}
			var problem *fault.Error
			err = found.purge(ctx, entity)
			switch {
			case err == nil:
				purged++
				progressed = true
			case errors.As(err, &problem) && problem.Code == codeNotFound:
			default:
				slog.WarnContext(ctx, "expired trash record could not be purged", "record_type", entity.Type, "record_id", id, "error", err)
				failed = append(failed, id)
			}
		}
		if len(ids) < purgedAtOnce || !progressed {
			return purged, nil
		}
	}
}

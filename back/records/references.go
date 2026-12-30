package records

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

const (
	mostDependents = 1000

	CodeReferenced = "record_referenced"
)

var languageCode = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)

func unavailable(key string) error {
	return fault.Field("invalid soft reference", key, "referenced entity or record is unavailable")
}

func checkReferences(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref, values record.Values) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	for index := range entity.References {
		reference := &entity.References[index]
		if values[reference.Field] == nil {
			continue
		}
		written, _ := values[reference.Field].(string)
		id, ok := clock.ParseID(written)
		if !ok {
			return unavailable(reference.Field)
		}
		target, err := reached(registry, reference, values)
		if err != nil {
			return err
		}
		if live, err := Reachable(ctx, tx, target, target.Read, id, " FOR SHARE"); err != nil {
			return err
		} else if !live {
			return unavailable(reference.Field)
		}
	}
	if err := checkTranslations(entity, values); err != nil {
		return err
	}
	return checkFiles(ctx, tx, entity, subject, values)
}

func reached(registry *record.Registry, reference *record.Reference, values record.Values) (*record.Entity, error) {
	if reference.Trait == "" {
		return registry.Require(reference.Target)
	}
	kind, ok := values[reference.TypeField].(string)
	if !ok {
		return nil, unavailable(reference.TypeField)
	}
	target, err := registry.Require(kind)
	if err == nil && !target.Has(reference.Trait) {
		return nil, unavailable(reference.TypeField)
	}
	return target, err
}

func Reachable(ctx context.Context, q database.Querier, entity *record.Entity, permission access.Permission, id, lock string) (bool, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return false, err
	}
	visible, err := scope.Visible(permission)
	if err != nil {
		return false, err
	}
	query := database.NewStatement("SELECT r.id FROM "+database.Quote(entity.Table)+" r WHERE r.id = ? AND ", id)
	entity.Live(query, scope, visible, "r")
	found, err := database.SelectFirst(ctx, q, database.Value[string], query.Add(lock))
	return found != nil, err
}

func checkTranslations(entity *record.Entity, values record.Values) error {
	for index := range entity.Fields {
		known := &entity.Fields[index]
		written, _ := values[known.Key].(string)
		if known.TranslationOf == "" || known.OwnerManaged || strings.TrimSpace(written) == "" {
			continue
		}
		if problem := translationProblem(entity.Field(known.TranslationOf), written); problem != "" {
			return fault.Field("invalid translations", known.Key, problem)
		}
	}
	return nil
}

func translationProblem(base *record.Field, written string) string {
	var content any
	texts, ok := map[string]any(nil), false
	if payload.Decode([]byte(written), &content) == nil {
		texts, ok = content.(map[string]any)
	}
	if !ok {
		return "must be an object of language codes and texts"
	}
	for _, language := range slices.Sorted(maps.Keys(texts)) {
		if !languageCode.MatchString(language) {
			return language + " is not a language code such as en or pt-BR"
		}
		translated, isText := texts[language].(string)
		if !isText {
			if texts[language] != nil {
				return language + " must be text"
			}
			continue
		}
		if base == nil {
			continue
		}
		if limit := base.Config.LongestText(base.Type); utf8.RuneCountInString(translated) > limit {
			return fmt.Sprintf("%s must have at most %d characters", language, limit)
		}
		if base.Type == field.Document && strings.TrimSpace(translated) != "" && !json.Valid([]byte(translated)) {
			return language + " must be valid JSON"
		}
	}
	return ""
}

func checkFiles(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref, values record.Values) error {
	for index := range entity.Fields {
		known := &entity.Fields[index]
		if !known.Type.IsFile() || known.OwnerManaged || values[known.Key] == nil {
			continue
		}
		written, _ := values[known.Key].(string)
		id, ok := clock.ParseID(strings.TrimSpace(written))
		if !ok {
			return fault.Field("invalid file", known.Key, "must be a valid file id")
		}
		kind, err := database.First(ctx, tx, database.Value[string], "SELECT f.mime_type FROM attachments a JOIN files f ON f.id = a.file_id "+
			"WHERE a.file_id = ? AND a.record_type = ? AND a.record_id = ? AND f.deleted_at IS NULL", id, subject.Type, subject.ID)
		switch {
		case err != nil:
			return err
		case kind == nil:
			return fault.Field("invalid file", known.Key, "must be a file attached to this record")
		case known.Type == field.Image && !strings.HasPrefix(*kind, "image/"):
			return fault.Field("invalid file", known.Key, "must be an image")
		}
	}
	return nil
}

func applyDeletePolicies(ctx context.Context, tx *database.Tx, target *record.Entity, subject change.Ref) error {
	removed := operationOf(tx).removed
	if removed[subject] {
		return nil
	}
	removed[subject] = true
	if len(removed) > mostDependents {
		return fault.New(fault.Validation, "", "reference cascade exceeds 1000 records")
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	system := access.System()
	system.Service = &access.Service{Kind: "reference_policy", ID: target.Name()}
	ctx = access.With(ctx, system)
	for _, source := range registry.All() {
		for index := range source.References {
			reference := &source.References[index]
			if !reference.Reaches(registry, target) {
				continue
			}
			if err := applyPolicy(ctx, tx, source, reference, target, subject); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyPolicy(ctx context.Context, tx *database.Tx, source *record.Entity, reference *record.Reference, target *record.Entity, subject change.Ref) error {
	dependents, err := dependentsOf(ctx, tx, source, reference, target, subject)
	if err != nil {
		return err
	}
	if len(dependents) > mostDependents {
		return fault.New(fault.Validation, "", "reference policy exceeds 1000 dependent records")
	}
	for _, id := range dependents {
		if operationOf(tx).removed[source.Ref(id)] {
			continue
		}
		switch reference.OnDelete {
		case record.Restrict:
			return fault.Newf(fault.Conflict, CodeReferenced, "%s is referenced by %s.%s", target.Name(), source.Name(), reference.Field)
		case record.Clear:
			err = clearReference(ctx, tx, source, reference, id)
		case record.Cascade:
			err = DeleteIn(ctx, tx, source, id)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func clearReference(ctx context.Context, tx *database.Tx, source *record.Entity, reference *record.Reference, id string) error {
	cleared := record.Values{reference.Field: nil}
	if reference.Trait != "" {
		cleared[reference.TypeField] = nil
	}
	if source.Field(reference.Field) == nil {
		cleared = record.Values{"custom_fields": cleared}
	}
	return UpdateIn(ctx, tx, source, id, cleared)
}

func dependentsOf(ctx context.Context, tx *database.Tx, source *record.Entity, reference *record.Reference, target *record.Entity, subject change.Ref) ([]string, error) {
	query := database.NewStatement("SELECT r.id FROM " + database.Quote(source.Table) + " r WHERE ")
	addReference(query, source, reference.Field)
	query.Add(" = ?", subject.ID)
	if reference.Trait != "" {
		query.Add(" AND ")
		addReference(query, source, reference.TypeField)
		query.Add(" IN (?, ?)", target.Name(), target.Type)
	}
	if source.DeletedColumn != "" {
		query.Add(" AND " + database.Column("r", source.DeletedColumn) + " IS NULL")
	}
	source.Parted(query, "r")
	return database.Select(ctx, tx, database.Value[string], query.Add(" ORDER BY r.id LIMIT 1001 FOR UPDATE"))
}

func addReference(s *database.Statement, source *record.Entity, key string) {
	if known := source.Field(key); known != nil {
		s.Add(known.Expression("r"))
		return
	}
	s.Add("(SELECT v.value_text FROM custom_field_values v JOIN field_definitions f ON f.id = v.field_id "+
		"WHERE v.record_id = r.id AND v.record_type = ? AND f.`key` = ?)", source.Type, key)
}

func checkOwnership(ctx context.Context, tx *database.Tx, write *record.Write) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	entity := write.Entity
	if scope.IsSystem() || scope.Service != nil || entity.OwnerColumn == "" {
		return nil
	}
	key := entity.OwnerKey()
	owner, _ := write.Values[key].(string)
	if owner == "" || owner == scope.UserID || write.Mode == record.Updating && write.Changed(key) == nil {
		return nil
	}
	permission := cmp.Or(entity.Create, entity.Read)
	if write.Mode == record.Updating {
		permission = cmp.Or(entity.Update, entity.Read)
	}
	reach, held := scope.ReachOf(permission)
	if held && reach == access.Organization {
		return nil
	}
	if held && reach == access.Team && len(scope.TeamIDs) > 0 {
		shared, err := database.SelectFirst(ctx, tx, database.Value[int],
			database.NewStatement("SELECT 1 FROM team_memberships WHERE user_id = ? AND team_id IN ", owner).AddList(scope.TeamIDs).Add(" LIMIT 1"))
		if err != nil || shared != nil {
			return err
		}
	}
	return fault.New(fault.Forbidden, access.CodePermissionDenied,
		"you can only assign this record to yourself or to someone within your access scope")
}

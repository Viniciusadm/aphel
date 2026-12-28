package org_export

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/identity"
	"aphel/installer"
	"aphel/module"
	"aphel/organization"
	"aphel/organization/settings"
	"aphel/record"
	"aphel/tenant"
)

func notEmpty(format string, arguments ...any) error {
	return fault.Newf(fault.Conflict, codeNotEmpty, format, arguments...)
}

type restoring struct {
	*reader
	*schema
	mapper
	content     *manifest
	definitions map[string]*record.Entity
	deferred    []deferred
	storageKeys []string
}

type deferred struct{ table, column, id, value string }

func (r *reader) administrator() (*member, error) {
	known, err := r.members()
	if err != nil {
		return nil, err
	}
	for index := range known {
		if one := &known[index]; one.Status == "active" && one.Role == access.AdminRole && one.Password != nil {
			return one, nil
		}
	}
	return nil, refused("the backup has no active administrator who can sign in")
}

func restore(ctx context.Context, location string) (*report, error) {
	opened, err := openArchive(location)
	if err != nil {
		return nil, err
	}
	defer opened.close()
	content, err := opened.manifest()
	if err != nil {
		return nil, err
	}
	owner, err := opened.administrator()
	if err != nil {
		return nil, err
	}
	known, err := loadSchema(ctx)
	if err != nil {
		return nil, err
	}
	before, err := known.capture(ctx)
	if err != nil {
		return nil, err
	}
	if err := found(ctx, content, owner); err != nil {
		return nil, err
	}
	changed(ctx)
	r := &restoring{reader: opened, schema: known, content: content}
	r.mapper = mapper{owner: owner.ID, report: &report{
		Source: content.Organization.Name, AphelVersion: content.AphelVersion, ExportID: content.ExportID, Preserved: true,
		Records: map[string]uint64{}, Datasets: map[string]uint64{}, MappedMembers: []string{}, UnmappedMembers: []string{},
		Skipped: map[string]uint64{}, Warnings: map[string]uint64{},
	}}
	if err := r.run(ctx); err != nil {
		slog.ErrorContext(ctx, "the backup restore failed; undoing the partial installation", "error", err)
		within := context.WithoutCancel(ctx)
		if failure := before.undo(within); failure != nil {
			slog.ErrorContext(ctx, "failed to undo a partial backup restore", "error", failure)
		}
		changed(ctx)
		return nil, err
	}
	changed(ctx)
	return r.report, nil
}

func changed(ctx context.Context) {
	module.Changed(ctx)
	organization.ConfigurationChanged(ctx)
}

func found(ctx context.Context, content *manifest, owner *member) error {
	email, valid := identity.ParseEmail(owner.Email)
	name := strings.TrimSpace(content.Organization.Name)
	switch {
	case !valid:
		return refused("invalid member: %s is not an e-mail address", owner.Email)
	case name == "" || strings.TrimSpace(owner.Name) == "":
		return refused("the organization and its administrator must have a name")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	chosen := settings.Preferences{Locale: content.Organization.Locale, Timezone: content.Organization.Timezone, Currency: content.Organization.Currency}
	err = db.Transaction(ctx, func(tx *database.Tx) error {
		return installer.Found(ctx, tx, name, chosen, installer.Owner{ID: owner.ID, Email: email, Name: strings.TrimSpace(owner.Name), Password: *owner.Password})
	})
	if fault.From(err).Kind == fault.NotFound && err != nil {
		return notEmpty("this installation is already set up; a backup is only restored into an empty installation")
	}
	return err
}

func (r *restoring) run(ctx context.Context) error {
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	scope, err := app.LoadScope(ctx, r.owner)
	if err != nil {
		return err
	}
	if scope == nil {
		return fault.New(fault.Internal, "", "the restored administrator has no access scope")
	}
	circumstances := change.From(ctx)
	circumstances.IP = nil
	ctx = change.With(access.With(ctx, scope), circumstances)
	if err := r.refuseRecords(ctx); err != nil {
		return err
	}
	if r.report.Configuration, err = r.configure(ctx); err != nil {
		return err
	}
	changed(ctx)
	if err := r.mapMembers(ctx); err != nil {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	r.definitions = map[string]*record.Entity{}
	for _, entity := range registry.All() {
		r.definitions[entity.Type] = entity
	}
	entities, sets, err := r.chosen(ctx)
	if err != nil {
		return err
	}
	if err := r.mapConfiguration(ctx); err != nil {
		return err
	}
	if err := r.write(ctx, entities, sets); err != nil {
		r.discard(context.WithoutCancel(ctx))
		return err
	}
	return nil
}

func (r *restoring) refuseRecords(ctx context.Context) error {
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	tables := []string{"notes", "attachments", "line_items"}
	for _, entity := range registry.All() {
		tables = append(tables, entity.Table)
	}
	filled, err := r.occupied(ctx, tables)
	if err == nil && filled {
		err = notEmpty("the installation already has records; a backup is only restored into an empty installation")
	}
	return err
}

func (r *restoring) configure(ctx context.Context) (any, error) {
	var content json.RawMessage
	if err := r.document(packageFile, &content); err != nil {
		return nil, err
	}
	if string(content) == "null" {
		return map[string]any{"skipped": true}, nil
	}
	packages, err := configuration.PackagesOf(ctx)
	if err != nil {
		return nil, err
	}
	source := configuration.Source{Package: content}
	plan, err := packages.Plan(ctx, source)
	if err != nil {
		return nil, err
	}
	if !plan.Valid {
		violations := make([]fault.Violation, len(plan.Issues))
		for index, issue := range plan.Issues {
			violations[index] = fault.Violation{Field: issue.Path, Message: issue.Message}
		}
		failure := fault.From(fault.Fields("the configuration package of the export is not valid here", violations...))
		failure.Code = configuration.CodeInvalidPackage
		return nil, failure
	}
	decisions, unresolved := configuration.Decisions{}, []string{}
	for index := range plan.Items {
		item := &plan.Items[index]
		if item.Action != configuration.SkipConflict {
			continue
		}
		if item.Resolvable() {
			decisions[item.ID] = configuration.ApplyConflict
		} else {
			unresolved = append(unresolved, item.ID)
		}
	}
	applied, err := packages.Apply(ctx, configuration.ApplyRequest{Source: source, Decisions: decisions, Fingerprint: plan.Fingerprint})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"install_id": applied.Install.ID, "create": applied.Summary.Create, "update": applied.Summary.Update,
		"skip_conflict": applied.Summary.SkipConflict, "unchanged": applied.Summary.Unchanged, "unresolved_conflicts": unresolved,
	}, nil
}

func (r *restoring) mapMembers(ctx context.Context) error {
	present, err := membersByEmail(ctx)
	if err != nil {
		return err
	}
	archived, err := r.members()
	if err != nil {
		return err
	}
	r.users = map[string]string{}
	var added []*member
	for index := range archived {
		one := &archived[index]
		email := strings.ToLower(one.Email)
		if user, known := present[email]; known {
			delete(present, email)
			r.users[one.ID] = user
			r.report.MappedMembers = append(r.report.MappedMembers, one.Email)
			continue
		}
		_, valid := identity.ParseEmail(one.Email)
		if _, identified := clock.ParseID(one.ID); !identified || !valid {
			r.report.UnmappedMembers = append(r.report.UnmappedMembers, one.Email)
			continue
		}
		r.users[one.ID], added = one.ID, append(added, one)
	}
	db, err := tenant.DB(ctx)
	if err != nil || len(added) == 0 {
		return err
	}
	now := clock.Now()
	return db.Transaction(ctx, func(tx *database.Tx) error {
		for _, one := range added {
			if err := one.insert(ctx, tx, now); err != nil {
				return err
			}
			r.report.MappedMembers = append(r.report.MappedMembers, one.Email)
		}
		return nil
	})
}

func (r *restoring) chosen(ctx context.Context) ([]*record.Entity, []*dataset, error) {
	var entities []*record.Entity
	present := map[string]bool{}
	owned := map[string][]string{filesTable: nil}
	collect := func(table, path string) error {
		return r.lines(path, func(line []byte) error {
			var known struct{ ID any }
			if err := json.Unmarshal(line, &known); err != nil {
				return unreadable(path, err)
			}
			if id, _ := known.ID.(string); id != "" {
				owned[table] = append(owned[table], id)
			}
			return nil
		})
	}
	for _, one := range r.content.Entries {
		if one.Name == nil {
			continue
		}
		switch one.Kind {
		case recordsEntry:
			entity := r.definitions[*one.Name]
			if entity == nil {
				if one.Count > 0 {
					r.report.warn("%s: record type does not exist in the destination, %d records skipped", *one.Name, one.Count)
				}
				continue
			}
			entities = append(entities, entity)
			if err := collect(entity.Table, one.Path); err != nil {
				return nil, nil, err
			}
		case datasetEntry:
			present[*one.Name] = r.accept(&one)
		}
	}
	var sets []*dataset
	for index := range datasets {
		if known := &datasets[index]; present[known.table] {
			sets = append(sets, known)
			if err := collect(known.table, known.path()); err != nil {
				return nil, nil, err
			}
		}
	}
	if err := collect(filesTable, filesFile); err != nil {
		return nil, nil, err
	}
	return inRestoreOrder(entities), sets, r.refuseTaken(ctx, owned)
}

func (r *restoring) accept(one *entry) bool {
	at := slices.IndexFunc(datasets, func(known dataset) bool { return known.table == *one.Name })
	if at < 0 {
		return false
	}
	if r.tables[*one.Name] == nil {
		if one.Count > 0 {
			r.report.warn("%s: the module that owns this data is not installed in the destination, %d rows skipped", *one.Name, one.Count)
		}
		return false
	}
	if one.Count > 0 && datasets[at].warning != "" {
		r.report.warn("%s", datasets[at].warning)
	}
	return true
}

func (r *restoring) refuseTaken(ctx context.Context, owned map[string][]string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	taken := 0
	for _, table := range slices.Sorted(maps.Keys(owned)) {
		known, err := r.require(table)
		if err != nil {
			return err
		}
		count, err := known.taken(ctx, db, owned[table])
		if err != nil {
			return err
		}
		taken += count
	}
	if taken > 0 {
		return notEmpty("%d ids of the archive already exist in this installation; restore with new ids", taken)
	}
	return nil
}

func (r *restoring) mapConfiguration(ctx context.Context) error {
	old, err := r.keys()
	if err != nil {
		return err
	}
	current, err := configKeys(ctx)
	if err != nil {
		return err
	}
	r.config = map[configKind]map[string]string{}
	for kind, targets := range current {
		byKey := map[string]string{}
		for id, key := range targets {
			byKey[key] = id
		}
		r.config[kind] = map[string]string{}
		for id, key := range old[kind] {
			if known, found := byKey[key]; found {
				r.config[kind][id] = known
			}
		}
	}
	return nil
}

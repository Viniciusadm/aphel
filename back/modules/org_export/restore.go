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
	"aphel/database"
	"aphel/fault"
	"aphel/identity"
	"aphel/installer"
	"aphel/modadmin"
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
	packaged    map[string]any
	settled     map[string]bool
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
	r := &restoring{reader: opened, schema: known, content: content, settled: map[string]bool{}}
	r.mapper = mapper{owner: owner.ID, moved: map[string]string{}, report: &report{
		Source: content.Organization.Name, AphelVersion: content.AphelVersion, ExportID: content.ExportID, Preserved: true,
		Records: map[string]uint64{}, Datasets: map[string]uint64{}, MappedMembers: []string{}, UnmappedMembers: []string{},
		Skipped: map[string]uint64{}, Warnings: map[string]uint64{},
	}}
	if err := r.readPackage(); err != nil {
		return nil, err
	}
	before, err := known.capture(ctx)
	if err != nil {
		return nil, err
	}
	modules, err := r.modules(ctx)
	if err != nil {
		return nil, err
	}
	if err := found(ctx, content, owner, modules); err != nil {
		return nil, err
	}
	changed(ctx)
	if err := r.run(ctx, modules); err != nil {
		slog.ErrorContext(ctx, "the backup restore failed; undoing the partial installation", "error", err)
		within := context.WithoutCancel(ctx)
		if failure := before.undo(within); failure != nil {
			slog.ErrorContext(ctx, "failed to undo a partial backup restore", "error", failure)
		}
		changed(ctx)
		return nil, err
	}
	changed(ctx)
	for _, warning := range slices.Sorted(maps.Keys(r.report.Warnings)) {
		slog.WarnContext(ctx, "part of the backup was not restored as it was", "reason", warning, "times", r.report.Warnings[warning])
	}
	return r.report, nil
}

func changed(ctx context.Context) {
	module.Changed(ctx)
	organization.ConfigurationChanged(ctx)
}

func found(ctx context.Context, content *manifest, owner *member, modules []*modadmin.Prepared) error {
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
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	ctx = access.With(unaddressed(ctx), access.NewScope(owner.ID, access.AdminRole, nil))
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		founder := installer.Owner{ID: owner.ID, Email: email, Name: strings.TrimSpace(owner.Name), Password: *owner.Password}
		if err := installer.Found(ctx, tx, name, chosen, founder); err != nil {
			return err
		}
		return installer.Enable(ctx, tx, app, modules)
	})
	if fault.From(err).Kind == fault.NotFound && err != nil {
		return notEmpty("this installation is already set up; a backup is only restored into an empty installation")
	}
	return err
}

func unaddressed(ctx context.Context) context.Context {
	circumstances := change.From(ctx)
	circumstances.IP = nil
	return change.With(ctx, circumstances)
}

func (r *restoring) administered(ctx context.Context) (context.Context, error) {
	changed(ctx)
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := app.LoadScope(ctx, r.owner)
	if err != nil {
		return nil, err
	}
	if scope == nil {
		return nil, fault.New(fault.Internal, "", "the restored administrator has no access scope")
	}
	return access.With(ctx, scope), nil
}

func (r *restoring) run(ctx context.Context, modules []*modadmin.Prepared) error {
	ctx, err := r.administered(unaddressed(ctx))
	if err != nil {
		return err
	}
	if err := r.refuseRecords(ctx); err != nil {
		return err
	}
	installer.Start(ctx, modules)
	if r.report.Configuration, err = r.configure(ctx); err != nil {
		return err
	}
	if ctx, err = r.administered(ctx); err != nil {
		return err
	}
	if err := r.restoreRoles(ctx); err != nil {
		return err
	}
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
	if err := r.reuse(ctx, entities, sets); err != nil {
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
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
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
				r.config[kind][id], r.moved[id], r.settled[id] = known, known, true
			}
		}
	}
	return nil
}

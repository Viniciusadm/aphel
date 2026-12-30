package setup

import (
	"context"
	"net/http"
	"slices"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/modadmin"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/pack"
	"aphel/modules/wasm_runtime/store"
	"aphel/tenant"
)

const (
	codePluginsInvalid = "plugin_pack_plugins_invalid"

	install   = "install"
	upgrade   = "upgrade"
	unchanged = "unchanged"
)

func InstallPackage(ctx context.Context, wanted *Request) (*Outcome, error) {
	read, err := bundle.Read(wanted.Content)
	if err != nil {
		return nil, err
	}
	prepared, err := Prepare(ctx, read, &Around{})
	if err != nil {
		return nil, err
	}
	declared := read.Manifest
	presets, err := SelectedPresets(declared, wanted.Presets)
	if err != nil {
		return nil, err
	}
	if wanted.DryRun {
		consent, err := prepared.Consent(ctx)
		if err != nil {
			return nil, err
		}
		return outcome(http.StatusOK, declared.Key, declared.Version, consent), nil
	}
	if err := prepared.Admit(wanted.Consent); err != nil {
		return nil, err
	}
	var known *string
	if prepared.Previous != nil {
		known = prepared.Previous.Pack
	}
	installed, err := prepared.Install(ctx, presets, known)
	if err != nil {
		return nil, err
	}
	view, err := DescribeOne(ctx, installed)
	if err != nil {
		return nil, err
	}
	return outcome(http.StatusCreated, declared.Key, declared.Version, view), nil
}

type InstalledPack struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description *string  `json:"description"`
	Plugins     []string `json:"plugins"`
	InstalledAt string   `json:"installed_at"`
	UpdatedAt   string   `json:"updated_at"`
}

func Packs(ctx context.Context) ([]InstalledPack, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	plugins, err := store.List(ctx, db)
	if err != nil {
		return nil, err
	}
	members := map[string][]string{}
	for _, plugin := range plugins {
		if plugin.Pack != nil {
			members[*plugin.Pack] = append(members[*plugin.Pack], plugin.Key)
		}
	}
	known, err := store.Packs(ctx, db)
	found := []InstalledPack{}
	for _, saved := range known {
		if len(members[saved.Key]) > 0 {
			found = append(found, InstalledPack{
				saved.Key, saved.Name, saved.Version, saved.Description, members[saved.Key], clock.Offset(saved.InstalledAt), clock.Offset(saved.UpdatedAt),
			})
		}
	}
	return found, err
}

type labeled struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value any    `json:"value"`
}

func labels(plugin *manifest.Manifest, values map[string]any) []labeled {
	found := []labeled{}
	for _, key := range sortedNames(values) {
		label := key
		if setting := plugin.Setting(key); setting != nil {
			label = setting.Label
		}
		found = append(found, labeled{key, label, values[key]})
	}
	return found
}

type memberConsent struct {
	Key      string       `json:"key"`
	Name     string       `json:"name"`
	Version  string       `json:"version"`
	Action   string       `json:"action"`
	Settings []labeled    `json:"settings"`
	Consent  *ConsentView `json:"consent"`
	Error    *Problem     `json:"error"`
}

type packConsent struct {
	Key              string              `json:"key"`
	Name             string              `json:"name"`
	Version          string              `json:"version"`
	Description      *string             `json:"description"`
	InstalledVersion *string             `json:"installed_version"`
	RolePresets      []string            `json:"role_presets"`
	Web              bool                `json:"web"`
	Plugins          []memberConsent     `json:"plugins"`
	Modules          []string            `json:"modules_to_enable"`
	Configuration    []ConfigurationPlan `json:"configuration"`
	Provisions       []ProvisionPlan     `json:"provisions"`
}

type memberResult struct {
	Key     string   `json:"key"`
	Version string   `json:"version"`
	Action  string   `json:"action"`
	Status  string   `json:"status"`
	Error   *Problem `json:"error"`
}

type packResult struct {
	Key           string                `json:"key"`
	Name          string                `json:"name"`
	Version       string                `json:"version"`
	Description   *string               `json:"description"`
	Complete      bool                  `json:"complete"`
	Plugins       []memberResult        `json:"plugins"`
	Modules       []string              `json:"modules_enabled"`
	Configuration []ConfigurationResult `json:"configuration"`
	Provisions    []ProvisionResult     `json:"provisions"`
}

type packMember struct {
	*pack.Member
	prepared *Prepared
	presets  []string
	failure  error
}

func (m *packMember) action() string {
	switch {
	case m.prepared == nil || m.prepared.Previous == nil:
		return install
	case m.prepared.Previous.Checksum == m.Package.Checksum:
		return unchanged
	}
	return upgrade
}

type packInstall struct {
	*pack.Pack
	request  *Request
	modules  []string
	members  []packMember
	previous *string
}

func InstallPack(ctx context.Context, wanted *Request) (*Outcome, error) {
	read, err := pack.Read(wanted.Content)
	if err != nil {
		return nil, err
	}
	plan := &packInstall{Pack: read, request: wanted}
	if plan.modules, err = Requirements(ctx, read); err != nil {
		return nil, err
	}
	if err := plan.prepare(ctx); err != nil {
		return nil, err
	}
	if wanted.DryRun {
		consent, err := plan.consent(ctx)
		if err != nil {
			return nil, err
		}
		return outcome(http.StatusOK, read.Manifest.Key, read.Manifest.Version, consent), nil
	}
	if err := plan.admit(ctx); err != nil {
		return nil, err
	}
	return plan.run(ctx)
}

func (p *packInstall) prepare(ctx context.Context) error {
	operations, err := hostOperations(ctx)
	if err != nil {
		return err
	}
	if err := p.CheckOperations(operations); err != nil {
		return err
	}
	selected := p.request.Presets
	if len(selected) == 0 && p.request.DryRun {
		selected = p.Manifest.RolePresets
	}
	around := &Around{Operations: p.Operations(), Pack: p.Manifests(), Pending: p.modules}
	for index := range p.Members {
		member := packMember{Member: &p.Members[index]}
		declared := member.Package.Manifest
		member.prepared, member.failure = Prepare(ctx, member.Package, around)
		if member.failure == nil {
			member.prepared.Conflicts = slices.DeleteFunc(member.prepared.Conflicts, func(known Conflict) bool { return around.member(known.Other) })
			own := slices.DeleteFunc(slices.Clone(selected), func(key string) bool { return preset(declared, key) == nil })
			member.presets, member.failure = SelectedPresets(declared, own)
		}
		p.members = append(p.members, member)
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	known, err := store.Packs(ctx, db)
	for index := range known {
		if known[index].Key == p.Manifest.Key {
			p.previous = &known[index].Version
		}
	}
	return err
}

func (p *packInstall) consent(ctx context.Context) (*packConsent, error) {
	declared := p.Manifest
	consent := &packConsent{
		Key: declared.Key, Name: declared.Name, Version: declared.Version, Description: declared.Description,
		InstalledVersion: p.previous, RolePresets: listed(declared.RolePresets), Modules: p.modules, Plugins: []memberConsent{},
	}
	for index := range p.members {
		member := &p.members[index]
		plugin := member.Package.Manifest
		view := memberConsent{Key: plugin.Key, Name: plugin.Name, Version: plugin.Version, Action: install, Settings: labels(plugin, member.Settings)}
		if member.failure != nil {
			view.Error = ProblemOf(member.failure)
		} else {
			view.Action, view.Settings = member.action(), labels(plugin, PendingSettings(member.Settings, member.prepared.Previous))
			known, err := member.prepared.Consent(ctx)
			if err != nil {
				return nil, err
			}
			view.Consent = known
		}
		consent.Web = consent.Web || plugin.Web != nil
		consent.Plugins = append(consent.Plugins, view)
	}
	var err error
	if consent.Configuration, err = PlanConfiguration(ctx, p.Pack); err != nil {
		return nil, err
	}
	consent.Provisions, err = PlanProvisions(ctx, declared, p.modules)
	return consent, err
}

func refusedPack(code, message, name string, details any) error {
	return &fault.Error{Kind: fault.Validation, Code: code, Message: message, Details: map[string]any{name: details}}
}

func (p *packInstall) admit(ctx context.Context) error {
	type failure struct {
		Plugin string   `json:"plugin"`
		Error  *Problem `json:"error"`
	}
	var failures []failure
	for index := range p.members {
		if member := &p.members[index]; member.failure != nil {
			failures = append(failures, failure{member.Package.Manifest.Key, ProblemOf(member.failure)})
		}
	}
	if len(failures) > 0 {
		return refusedPack(codePluginsInvalid, "some plugins of the pack are invalid; nothing was installed", "plugins", failures)
	}
	provisions, err := PlanProvisions(ctx, p.Manifest, p.modules)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(provisions, func(plan ProvisionPlan) bool { return plan.Error != nil }) {
		return refusedPack(pack.CodeInvalid, "the pack needs unavailable provisioners; nothing was installed", "provisions", provisions)
	}
	acknowledged := p.request.Consent.WebVersion
	reviewed := acknowledged != nil && *acknowledged == p.Manifest.Version
	for index := range p.members {
		member := &p.members[index]
		if member.action() == unchanged {
			continue
		}
		if member.Package.Manifest.Web != nil && !reviewed {
			return fault.New(fault.Conflict, codeUnacknowledged,
				"the pack has integrated frontend code; send acknowledge_web_version=<pack version> after reviewing its session-level access")
		}
		if err := member.prepared.accepted(p.request.Consent.Conflicts); err != nil {
			return err
		}
	}
	return nil
}

func (p *packInstall) run(ctx context.Context) (*Outcome, error) {
	for _, key := range p.modules {
		if _, err := modadmin.Enable(ctx, key); err != nil {
			return nil, err
		}
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	declared := p.Manifest
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		installer, err := Installer(ctx, tx)
		if err != nil {
			return err
		}
		return store.SavePack(ctx, tx, &store.Pack{Key: declared.Key, Name: declared.Name, Version: declared.Version, Description: declared.Description}, declared, installer)
	})
	if err != nil {
		return nil, err
	}
	result := &packResult{
		Key: declared.Key, Name: declared.Name, Version: declared.Version, Description: declared.Description,
		Modules: p.modules, Provisions: []ProvisionResult{},
	}
	broken := p.installMembers(ctx, db, result)
	if err := p.recordInstall(ctx, db, result); err != nil {
		return nil, err
	}
	catalog.Changed(ctx)
	var refused bool
	if result.Configuration, refused, err = ApplyConfiguration(ctx, p.Pack, broken); err != nil {
		return nil, err
	}
	if broken = broken || refused; !broken {
		if result.Provisions, broken, err = RunProvisions(ctx, declared); err != nil {
			return nil, err
		}
	}
	status := http.StatusCreated
	if result.Complete = !broken; broken {
		status = http.StatusMultiStatus
	}
	return outcome(status, declared.Key, declared.Version, result), nil
}

var statuses = map[string]string{install: "installed", upgrade: "upgraded", unchanged: unchanged}

func (p *packInstall) installMembers(ctx context.Context, db *database.DB, result *packResult) (broken bool) {
	for index := range p.members {
		member := &p.members[index]
		plugin := member.Package.Manifest
		done := memberResult{Key: plugin.Key, Version: plugin.Version, Action: member.action(), Status: skipped}
		if !broken {
			done.Status = statuses[done.Action]
			if err := p.installMember(ctx, db, member); err != nil {
				broken, done.Status, done.Error = true, failed, ProblemOf(err)
			}
		}
		result.Plugins = append(result.Plugins, done)
	}
	return broken
}

func (p *packInstall) installMember(ctx context.Context, db *database.DB, member *packMember) error {
	key := member.Package.Manifest.Key
	if member.action() == unchanged {
		if err := store.SetPack(ctx, db, key, p.Manifest.Key); err != nil {
			return err
		}
	} else if _, err := member.prepared.Install(ctx, member.presets, &p.Manifest.Key); err != nil {
		return err
	}
	if len(member.Settings) == 0 {
		return nil
	}
	plugin, err := Installed(ctx, key)
	if err == nil {
		_, err = FillSettings(ctx, plugin, member.Settings)
	}
	return err
}

func (p *packInstall) recordInstall(ctx context.Context, db *database.DB, result *packResult) error {
	installed := mapped(result.Plugins, func(done *memberResult) map[string]string {
		return map[string]string{"plugin": done.Key, "status": done.Status}
	})
	var previous any
	if p.previous != nil {
		previous = *p.previous
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return Record(ctx, tx, "plugin.pack_installed", p.Manifest.Key, []change.Field{
			{Field: "version", Old: previous, New: p.Manifest.Version}, {Field: "plugins", New: installed},
		})
	})
}

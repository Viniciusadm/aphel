package setup_test

import (
	"slices"
	"strings"
	"testing"

	"aphel/fault"
	"aphel/modadmin"
	"aphel/module"
	"aphel/modules/wasm_runtime/setup"
)

const shelf = `[[entities]]
key = "shelf"
label = "Shelf"
label_plural = "Shelves"
extensible = true
[[entities.fields]]
key = "place"
label = "Place"
type = "text"
[[entities.fields]]
key = "size"
label = "Size"
type = "number"
`

func TestPlugins(t *testing.T) {
	s := open(t)
	for _, one := range []struct {
		name  string
		check func(*stage)
	}{
		{"nothing changes in a dry run", dryRunsChangeNothing},
		{"code of the interface is admitted by version", interfaceIsAdmittedByVersion},
		{"another plugin that needs it keeps it", dependentsKeepAPlugin},
		{"overlaps are acknowledged", overlapsAreAcknowledged},
		{"a replaced module comes back with the last holder", replacedModulesComeBack},
		{"a module in use is not replaced", modulesInUseAreNotReplaced},
		{"roles receive what the plugin grants", rolesReceiveGrants},
		{"settings are checked and kept", settingsAreCheckedAndKept},
		{"the entities follow the plugin", entitiesFollowThePlugin},
		{"a field never changes its type", fieldsKeepTheirType},
		{"a pack brings modules, plugins and records", packsBringEverything},
		{"a pack with an invalid plugin installs nothing", invalidPacksInstallNothing},
		{"records of a pack respect what people did", packRecordsRespectPeople},
	} {
		t.Run(one.name, func(t *testing.T) { one.check(&stage{t, s.db, s.ctx}) })
	}
}

func dryRunsChangeNothing(s *stage) {
	done, err := setup.InstallPackage(s.ctx, &setup.Request{Content: plugin(s.T, "dry", "1.0.0", ""), DryRun: true})
	s.must(err)
	if view, ok := done.Body.(*setup.ConsentView); !ok || view.InstalledVersion != nil || done.Changed || len(s.installed()) != 0 {
		s.Errorf("answered %+v with %v installed", done, s.installed())
	}
	_, err = setup.Installed(s.ctx, "dry")
	s.refused("the plugin of a dry run", err, "plugin_not_found")
}

func interfaceIsAdmittedByVersion(s *stage) {
	web := "[web]\nentry = \"web/index.js\"\n"
	s.refused("without reviewing", s.try("screen", "1.0.0", web, setup.Consent{}), "plugin_web_unacknowledged")
	s.refused("another version", s.try("screen", "1.0.0", web, setup.Consent{WebVersion: new("0.9.0")}), "plugin_web_unacknowledged")
	s.must(s.try("screen", "1.0.0", web, setup.Consent{WebVersion: new("1.0.0")}))
	_, err := setup.Toggle(s.ctx, "screen", false, setup.Consent{})
	s.must(err)
	_, err = setup.Toggle(s.ctx, "screen", true, setup.Consent{})
	s.refused("enabling without reviewing", err, "plugin_web_unacknowledged")
	s.remove("screen")
}

func dependentsKeepAPlugin(s *stage) {
	provider := "[provides]\ncontracts = [\"desk@1\"]\n"
	s.refused("without a provider", s.try("client", "1.0.0", "[uses]\nrequired = [\"desk@1\"]\n", setup.Consent{}), "plugin_contract_unavailable")
	s.install("desk", "1.0.0", provider)
	s.install("client", "1.0.0", "[uses]\nrequired = [\"desk@1\"]\n")
	_, err := setup.Toggle(s.ctx, "desk", false, setup.Consent{})
	s.refused("disabling", err, "plugin_has_dependents")
	s.refused("uninstalling", setup.Uninstall(s.ctx, "desk", false), "plugin_has_dependents")
	s.refused("a version that offers less", s.try("desk", "2.0.0", "", setup.Consent{}), "plugin_has_dependents")
	s.install("other", "1.0.0", provider)
	if _, err := setup.Toggle(s.ctx, "desk", false, setup.Consent{}); err != nil {
		s.Errorf("with another provider: %v", err)
	}
	if found := s.installed(); !slices.Equal(found, []string{"client", "other"}) {
		s.Errorf("enabled %v", found)
	}
	s.remove("client", "desk", "other")
}

func overlapsAreAcknowledged(s *stage) {
	clerk := "requires = [\"settings.manage\"]\n[[role_presets]]\nkey = \"clerk\"\nlabel = \"Clerk\"\npermissions = [\"settings.manage\"]\n"
	s.install("first", "1.0.0", clerk)
	s.refused("the same role preset", s.try("second", "1.0.0", clerk, setup.Consent{}), "plugin_conflicts_unacknowledged")
	s.must(s.try("second", "1.0.0", clerk, setup.Consent{Conflicts: true}))
	s.refused("installing again", s.try("second", "1.0.1", clerk, setup.Consent{}), "plugin_conflicts_unacknowledged")
	s.remove("first")
	s.install("second", "1.0.1", clerk)
	s.remove("second")
}

func replacedModulesComeBack(s *stage) {
	_, err := modadmin.Enable(s.ctx, "notes")
	s.must(err)
	replacing := "[provides]\ncontracts = [\"notes@1\"]\n"
	s.install("mine", "1.0.0", replacing)
	if s.enabled("notes") {
		s.Error("the replaced module is still enabled")
	}
	_, err = modadmin.Enable(s.ctx, "notes")
	s.refused("enabling a held module", err, "module_held_by_extension")
	s.install("yours", "1.0.0", replacing)
	s.remove("mine")
	if s.enabled("notes") {
		s.Error("the module came back while another plugin replaces it")
	}
	_, err = setup.Toggle(s.ctx, "yours", false, setup.Consent{})
	s.must(err)
	if !s.enabled("notes") {
		s.Error("the module did not come back")
	}
	_, err = setup.Toggle(s.ctx, "yours", true, setup.Consent{})
	s.must(err)
	if s.enabled("notes") {
		s.Error("enabling the plugin did not replace the module again")
	}
	s.install("yours", "2.0.0", "")
	if !s.enabled("notes") {
		s.Error("a version that replaces nothing kept the module")
	}
	s.remove("yours")
}

func modulesInUseAreNotReplaced(s *stage) {
	s.install("reader", "1.0.0", "requires = [\"note.read\"]\n")
	replacing := "[provides]\ncontracts = [\"notes@1\"]\n"
	s.refused("used by a plugin", s.try("mine", "1.0.0", replacing, setup.Consent{}), "plugin_module_conflict_blocked")
	_, err := modadmin.Disable(s.ctx, "notes")
	s.refused("disabling a module in use", err, "module_required_by_extension")
	s.remove("reader")
	_, err = modadmin.Enable(s.ctx, "tasks")
	s.must(err)
	s.refused("used by a module", s.try("mine", "1.0.0", replacing, setup.Consent{}), "plugin_module_conflict_blocked")
	_, err = modadmin.Disable(s.ctx, "tasks")
	s.must(err)
	_, err = modadmin.Disable(s.ctx, "notes")
	s.must(err)
	s.refused("the permission of a disabled module", s.try("reader", "1.0.0", "requires = [\"note.read\"]\n", setup.Consent{}), "plugin_dependency_unavailable")
}

func rolesReceiveGrants(s *stage) {
	grants := "[[permissions]]\nkey = \"desk.run\"\nlabel = \"Run\"\ngrant_to = [\"manager\"]\n[[role_presets]]\nkey = \"clerk\"\nlabel = \"Clerk\"\npermissions = [\"desk.run\"]\nscope = \"team\"\n"
	s.refused("an unknown preset", s.try("desk", "1.0.0", grants, setup.Consent{}, "boss"), "plugin_role_preset_unknown")
	s.install("desk", "1.0.0", grants)
	granted := func() []string {
		return s.values("SELECT CONCAT(r.`key`, ' ', p.scope) FROM role_permissions p JOIN roles r ON r.id = p.role_id WHERE p.permission = 'desk.run' ORDER BY r.`key`")
	}
	if found := granted(); !slices.Equal(found, []string{"manager organization"}) {
		s.Errorf("without presets granted %v", found)
	}
	s.install("desk", "1.0.1", grants, "clerk", "clerk")
	if found := granted(); !slices.Equal(found, []string{"clerk team", "manager organization"}) {
		s.Errorf("with a preset granted %v", found)
	}
	plugin, err := setup.Installed(s.ctx, "desk")
	s.must(err)
	view, err := setup.DescribeOne(s.ctx, plugin)
	s.must(err)
	if len(view.Ungranted) != 0 || len(view.Grants) != 2 {
		s.Errorf("the grants are %+v without %v", view.Grants, view.Ungranted)
	}
	s.remove("desk")
}

func settingsAreCheckedAndKept(s *stage) {
	declared := "[[settings]]\nkey = \"days\"\nlabel = \"Days\"\ntype = \"number\"\nmax = 10\ndefault = 3\n"
	s.install("dated", "1.0.0", declared)
	current, err := setup.Installed(s.ctx, "dated")
	s.must(err)
	_, err = setup.Configure(s.ctx, current, map[string]any{"days": int64(11), "months": int64(1)})
	s.refused("invalid settings", err, "plugin_settings_invalid")
	if err != nil && len(fault.From(err).Fields) != 2 {
		s.Errorf("refused %v", fault.From(err).Fields)
	}
	configured, err := setup.Configure(s.ctx, current, map[string]any{"days": int64(7)})
	s.must(err)
	if changed, err := setup.FillSettings(s.ctx, configured, map[string]any{"days": int64(9)}); err != nil || changed {
		s.Errorf("a configured value was replaced: %t, %v", changed, err)
	}
	s.install("dated", "1.1.0", declared)
	if kept := s.values("SELECT CAST(settings AS CHAR) FROM plugins_installed WHERE plugin_key = 'dated'"); !slices.Equal(kept, []string{`{"days": 7}`}) {
		s.Errorf("the settings became %v", kept)
	}
	s.remove("dated")
}

func entitiesFollowThePlugin(s *stage) {
	s.refused("without who administers objects", s.try("library", "1.0.0", shelf, setup.Consent{}), "plugin_dependency_unavailable")
	_, err := modadmin.Enable(s.ctx, "objects")
	s.must(err)
	known := func() bool {
		registry, err := module.Registry(s.ctx)
		s.must(err)
		return registry.Find("library.shelf") != nil
	}
	s.install("library", "1.0.0", shelf)
	if !known() {
		s.Fatal("the entity is unknown")
	}
	s.install("library", "1.1.0", strings.Split(shelf, "[[entities.fields]]\nkey = \"size\"")[0])
	if left := s.values("SELECT `key` FROM field_definitions WHERE module_key = 'library' AND is_active ORDER BY `key`"); !slices.Equal(left, []string{"place"}) {
		s.Errorf("the active fields are %v", left)
	}
	_, err = setup.Toggle(s.ctx, "library", false, setup.Consent{})
	s.must(err)
	if known() {
		s.Error("the entity survived a disabled plugin")
	}
	_, err = setup.Toggle(s.ctx, "library", true, setup.Consent{})
	s.must(err)
	if !known() {
		s.Error("the entity did not come back with the plugin")
	}
	s.must(setup.Uninstall(s.ctx, "library", false))
	s.install("library", "1.2.0", shelf)
	if !known() {
		s.Error("the entity did not come back with the plugin installed again")
	}
	_, err = setup.Toggle(s.ctx, "library", false, setup.Consent{})
	s.must(err)
	s.install("library", "1.3.0", shelf)
	if known() {
		s.Error("a new version of a disabled plugin brought the entity back")
	}
	s.remove("library")
	if left := s.values("SELECT `key` FROM custom_objects WHERE module_key = 'library' UNION ALL SELECT `key` FROM field_definitions WHERE record_type = 'library.shelf'"); len(left) != 0 {
		s.Errorf("purging left %v", left)
	}
}

func fieldsKeepTheirType(s *stage) {
	s.install("library", "1.0.0", shelf)
	s.refused("a number as text", s.try("library", "1.1.0", strings.Replace(shelf, "\"number\"", "\"text\"", 1), setup.Consent{}), "plugin_field_type_changed")
	s.refused("another plugin with the field", s.try("extra", "1.0.0", "[[fields]]\nrecord_type = \"library.shelf\"\nkey = \"size\"\nlabel = \"Size\"\ntype = \"number\"\n", setup.Consent{}), "plugin_field_conflict")
	s.remove("library")
}

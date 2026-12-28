package setup_test

import (
	"net/http"
	"slices"
	"strings"

	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/pack"
	"aphel/modules/wasm_runtime/setup"
	"aphel/record"
	generic "aphel/records"
)

const (
	office   = "key = \"office\"\nname = \"Office\"\n"
	shelves  = "[[plugins]]\nfile = \"library.zip\"\n"
	settings = "[plugins.settings]\ndays = 5\n"
	days     = "[[settings]]\nkey = \"days\"\nlabel = \"Days\"\ntype = \"number\"\n"
	novels   = "[[provision]]\nkey = \"novels\"\nkind = \"record\"\ntarget = \"library.shelf\"\nmode = \"managed\"\ndata = { custom_fields = { name = \"Novels\", place = \"Hall\", size = 5 } }\n"
	chosen   = "[[provision]]\nkey = \"chosen\"\nkind = \"record\"\ntarget = \"library.shelf\"\ndepends_on = [\"novels\"]\n" +
		"data = { custom_fields = { name = { provision = \"novels\", field = \"id\", prefix = \"after \" } } }\n"
)

func (s *stage) pack(version, text string, plugins map[string][]byte, dry bool) (*setup.Outcome, error) {
	s.Helper()
	files := map[string]string{pack.File: office + "version = \"" + version + "\"\n" + text}
	for name, content := range plugins {
		files[name+".zip"] = string(content)
	}
	return setup.InstallPack(s.ctx, &setup.Request{Content: zipped(s.T, files), DryRun: dry})
}

func (s *stage) titles() []string {
	s.Helper()
	return s.values("SELECT title FROM custom_records WHERE deleted_at IS NULL ORDER BY title")
}

func (s *stage) resources() []string {
	s.Helper()
	return s.values("SELECT CONCAT(resource_key, ' ', status) FROM plugins_pack_resources WHERE pack_key = 'office' ORDER BY resource_key")
}

func packsBringEverything(s *stage) {
	library := map[string][]byte{"library": plugin(s.T, "library", "1.0.0", days+shelf)}
	text := "requires_modules = [\"tasks\"]\n" + shelves + settings + novels + chosen
	if _, err := s.pack("1.0.0", text, library, true); err != nil || len(s.installed()) != 0 || s.enabled("notes") {
		s.Errorf("a dry run installed %v, %v", s.installed(), err)
	}
	done, err := s.pack("1.0.0", text, library, false)
	s.must(err)
	if done.Status != http.StatusCreated {
		s.Fatalf("answered %+v", done.Body)
	}
	if !s.enabled("notes") || !s.enabled("tasks") {
		s.Error("the modules were not enabled")
	}
	titles := s.titles()
	if len(titles) != 2 || !strings.HasPrefix(titles[0], "after ") || titles[1] != "Novels" {
		s.Errorf("the records are %v", titles)
	}
	if found := s.resources(); !slices.Equal(found, []string{"chosen created", "novels created"}) {
		s.Errorf("the resources are %v", found)
	}
	if kept := s.values("SELECT CONCAT(pack_key, ' ', CAST(settings AS CHAR)) FROM plugins_installed"); !slices.Equal(kept, []string{`office {"days": 5}`}) {
		s.Errorf("the plugin has %v", kept)
	}
	version := s.values("SELECT CAST(version AS CHAR) FROM plugins_state")
	again, err := s.pack("1.0.1", text, library, false)
	s.must(err)
	if again.Status != http.StatusCreated || !slices.Equal(s.titles(), titles) || slices.Equal(version, s.values("SELECT CAST(version AS CHAR) FROM plugins_state")) {
		s.Errorf("installing again: %+v with %v", again.Body, s.titles())
	}
	if packs, err := setup.Packs(s.ctx); err != nil || len(packs) != 1 || packs[0].Version != "1.0.1" || !slices.Equal(packs[0].Plugins, []string{"library"}) {
		s.Errorf("the packs are %+v, %v", packs, err)
	}
}

func invalidPacksInstallNothing(s *stage) {
	before := s.installed()
	text := "[[plugins]]\nfile = \"fine.zip\"\n[[plugins]]\nfile = \"lost.zip\"\n"
	_, err := s.pack("2.0.0", text, map[string][]byte{"fine": plugin(s.T, "fine", "1.0.0", ""), "lost": plugin(s.T, "lost", "1.0.0", "[uses]\nrequired = [\"nobody@1\"]\n")}, false)
	s.refused("a plugin without what it needs", err, "plugin_pack_plugins_invalid")
	_, err = s.pack("2.0.0", "requires_modules = [\"nothing\"]\n", nil, false)
	s.refused("an unknown module", err, "plugin_pack_module_unavailable")
	_, err = s.pack("2.0.0", "requires_aphel = \">=99.0.0\"\nrequires_modules = [\"notes\"]\n", nil, false)
	s.refused("another Aphel", err, "plugin_pack_aphel_incompatible")
	_, err = s.pack("2.0.0", "[[provision]]\nkey = \"a\"\nkind = \"nothing\"\ndata = {}\n", nil, false)
	s.refused("an unknown kind of resource", err, pack.CodeInvalid)
	if after := s.installed(); !slices.Equal(before, after) {
		s.Errorf("the refusals installed %v", after)
	}
}

func packRecordsRespectPeople(s *stage) {
	library := map[string][]byte{"library": plugin(s.T, "library", "1.0.0", days+shelf)}
	install := func(version, resources string) {
		s.Helper()
		if _, err := s.pack(version, shelves+resources, library, false); err != nil {
			s.Fatal(err)
		}
	}
	install("1.1.0", strings.Replace(novels, "Novels", "Stories", 1))
	if found := s.titles(); !slices.Contains(found, "Stories") || slices.Contains(found, "Novels") {
		s.Errorf("the managed record did not follow the pack: %v", found)
	}
	registry, err := module.Registry(s.ctx)
	s.must(err)
	id := s.values("SELECT resource_id FROM plugins_pack_resources WHERE resource_key = 'novels'")[0]
	entity := registry.Find("library.shelf")
	s.must(generic.Update(s.ctx, entity, id, &generic.Input{Values: record.Values{}, Custom: record.Values{"name": "Ours"}}))
	install("1.2.0", strings.Replace(novels, "Novels", "Theirs", 1))
	if found := s.titles(); !slices.Contains(found, "Ours") || slices.Contains(found, "Theirs") {
		s.Errorf("the pack replaced what a person wrote: %v", found)
	}
	s.must(generic.Delete(s.ctx, entity, id))
	install("1.3.0", strings.Replace(novels, "Novels", "Back", 1))
	if found := s.titles(); slices.Contains(found, "Back") {
		s.Errorf("the pack brought back what a person deleted: %v", found)
	}
	if found := s.resources(); !slices.Contains(found, "novels removed_by_user") {
		s.Errorf("the resources are %v", found)
	}
	broken := strings.Replace(novels, "library.shelf", "library.nothing", 1)
	done, err := s.pack("1.4.0", shelves+strings.ReplaceAll(broken, "novels", "wrong")+strings.ReplaceAll(chosen, "novels", "wrong"), library, false)
	if err != nil || done.Status != http.StatusMultiStatus {
		s.Fatalf("a resource that cannot be created: %+v, %v", done, fault.From(err))
	}
	if found := s.resources(); !slices.Contains(found, "wrong failed") {
		s.Errorf("the resources are %v", found)
	}
}

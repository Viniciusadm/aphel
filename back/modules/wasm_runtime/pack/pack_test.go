package pack

import (
	"archive/zip"
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"aphel/fault"
	"aphel/modules/wasm_runtime/bundle"
)

const head = "key = \"office\"\nname = \"Office\"\nversion = \"1.0.0\"\n"

func zipped(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var written bytes.Buffer
	archive := zip.NewWriter(&written)
	for name, content := range files {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		entry.Write([]byte(content))
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return written.Bytes()
}

func plugin(t *testing.T, key, more string) string {
	t.Helper()
	return string(zipped(t, map[string]string{bundle.ManifestFile: fmt.Sprintf("key = %q\nname = %q\nversion = \"1.0.0\"\napi = 1\n%s", key, key, more)}))
}

func packOf(t *testing.T, plugins map[string]string) (*Pack, error) {
	t.Helper()
	files, text := map[string]string{}, head
	for key, more := range plugins {
		files[key+".zip"] = plugin(t, key, more)
		text += "[[plugins]]\nfile = \"" + key + ".zip\"\n"
	}
	files[File] = text
	return Read(zipped(t, files))
}

func keysOf(read *Pack) (keys []string) {
	for _, declared := range read.Manifests() {
		keys = append(keys, declared.Key)
	}
	return keys
}

func fieldsOf(err error) (fields []string) {
	if err != nil {
		for _, problem := range fault.From(err).Fields {
			fields = append(fields, problem.Field)
		}
	}
	return fields
}

func TestProblemsOfThePackNameTheField(t *testing.T) {
	resource := func(key, more string) string {
		return "[[provision]]\nkey = \"" + key + "\"\nkind = \"record\"\n" + more
	}
	good := "data = { a = 1 }\n"
	for name, one := range map[string]struct {
		text   string
		fields []string
	}{
		"valid":                {head + "requires_modules = [\"notes\"]\n", nil},
		"nothing inside":       {head, []string{"plugins"}},
		"bad identity":         {"key = \"Office\"\nname = \" \"\nversion = \"1\"\nrequires_aphel = \"new\"\nrequires_modules = [\"a\"]\n", []string{"key", "name", "version", "requires_aphel"}},
		"bad resource key":     {head + resource("Blog.one", good), []string{"provision[0].key"}},
		"repeated resource":    {head + resource("one", good) + resource("one", good), []string{"provision[1].key"}},
		"data out of a table":  {head + resource("one", "data = 3\n"), []string{"provision[0].data"}},
		"unknown dependency":   {head + resource("one", good+"depends_on = [\"two\"]\n"), []string{"provision[0].depends_on"}},
		"cycle":                {head + resource("one", good+"depends_on = [\"two\"]\n") + resource("two", good+"depends_on = [\"one\"]\n"), []string{"provision"}},
		"plugin not in it":     {head + "[[plugins]]\nfile = \"x.zip\"\n", []string{"plugins[0].file"}},
		"unknown role preset":  {head + "requires_modules = [\"notes\"]\nrole_presets = [\"clerk\"]\n", []string{"role_presets[0]"}},
		"missing folder":       {head + "configuration = [\"crm\"]\n", []string{"configuration[0]"}},
		"repeated empty names": {head + "configuration = [\"/\"]\n", []string{"configuration[0]"}},
	} {
		_, err := Read(zipped(t, map[string]string{File: one.text}))
		if fields := fieldsOf(err); !slices.Equal(fields, one.fields) || (err == nil) != (one.fields == nil) {
			t.Errorf("%s: %v on %v", name, err, fields)
		}
	}
	for name, files := range map[string]map[string]string{
		"without pack.toml": {"a.txt": ""}, "not UTF-8": {File: "\xff"}, "not TOML": {File: "[broken"}, "unknown field": {File: head + "colour = \"red\"\n"},
	} {
		if _, err := Read(zipped(t, files)); !fault.Is(err, CodeInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestResourcesComeAfterWhatTheyNeed(t *testing.T) {
	table := map[string]any{}
	declared := Manifest{Resources: []Resource{
		{Key: "page", Data: table, DependsOn: []string{"menu", "theme"}}, {Key: "menu", Data: table, DependsOn: []string{"theme"}}, {Key: "theme", Data: table}, {Key: "alone", Data: table},
	}}
	order, problems := declared.Order()
	var keys []string
	for _, known := range order {
		keys = append(keys, known.Key)
	}
	if len(problems) != 0 || !slices.Equal(keys, []string{"theme", "alone", "menu", "page"}) {
		t.Errorf("ordered %v, %v", keys, problems)
	}
}

func TestPluginsAreInstalledAfterTheOnesTheyUse(t *testing.T) {
	offers := "[[provides.operations]]\nkey = \"zeta.find\"\ndescription = \"Find\"\n"
	read, err := packOf(t, map[string]string{
		"alpha": "operations = [\"zeta.find\"]\n",
		"beta":  "[uses]\nrequired = [\"desk@1\"]\n",
		"delta": "",
		"gamma": "[provides]\ncontracts = [\"desk@1\"]\n",
		"zeta":  offers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if keys := keysOf(read); !slices.Equal(keys, []string{"delta", "gamma", "beta", "zeta", "alpha"}) {
		t.Errorf("ordered %v", keys)
	}
	_, err = packOf(t, map[string]string{
		"alone": "",
		"alpha": "operations = [\"zeta.find\"]\n",
		"zeta":  "events = [\"plugin.alpha.done\"]\n" + offers,
	})
	if !fault.Is(err, codeCycle) || !strings.HasSuffix(err.Error(), ": alpha, zeta") && !strings.HasSuffix(err.Error(), ": zeta, alpha") {
		t.Errorf("a cycle: %v", err)
	}
}

func TestNeededOperationsComeFromThePackOrTheHost(t *testing.T) {
	read, err := packOf(t, map[string]string{
		"alpha": "operations = [\"zeta.find\", \"people.find\", \"nobody.find\"]\n",
		"zeta":  "[[provides.operations]]\nkey = \"zeta.find\"\ndescription = \"Find\"\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := read.CheckOperations([]string{"people.find", "nobody.find"}); err != nil {
		t.Errorf("everything is offered: %v", err)
	}
	if err := read.CheckOperations([]string{"people.find"}); !fault.Is(err, codeMissing) || !strings.HasSuffix(err.Error(), ": alpha needs nobody.find") {
		t.Errorf("an operation is missing: %v", err)
	}
}

func TestSettingsOfPluginsAreCheckedInThePack(t *testing.T) {
	declared := "[[settings]]\nkey = \"days\"\nlabel = \"Days\"\ntype = \"number\"\nmax = 10\n[[settings]]\nkey = \"token\"\nlabel = \"Token\"\ntype = \"secret\"\n"
	for written, refused := range map[string]string{
		"days = 3": "", "days = 11": "plugins[0].settings.days", "token = \"x\"": "plugins[0].settings.token", "other = 1": "plugins[0].settings.other",
	} {
		_, err := Read(zipped(t, map[string]string{
			File: head + "[[plugins]]\nfile = \"a.zip\"\n[plugins.settings]\n" + written + "\n", "a.zip": plugin(t, "alpha", declared),
		}))
		if refused == "" && err != nil || refused != "" && (!fault.Is(err, codeSettingInvalid) || !slices.Equal(fieldsOf(err), []string{refused})) {
			t.Errorf("%s: %v on %v", written, err, fieldsOf(err))
		}
	}
	twice := head + "[[plugins]]\nfile = \"a.zip\"\n[[plugins]]\nfile = \"b.zip\"\n[[plugins]]\nfile = \"a.zip\"\n"
	if _, err := Read(zipped(t, map[string]string{File: twice, "a.zip": plugin(t, "alpha", ""), "b.zip": plugin(t, "alpha", "")})); !slices.Equal(fieldsOf(err), []string{"plugins[1].file", "plugins[2].file"}) {
		t.Errorf("repeated plugins: %v on %v", err, fieldsOf(err))
	}
}

func TestConfigurationFollowsTheLanguage(t *testing.T) {
	written := func(name string) string { return `{"format": "aphel-config", "name": "` + name + `"}` }
	read, err := Read(zipped(t, map[string]string{
		File:          head + "configuration = [\"/crm/\", \"desk\"]\n",
		"crm/en.json": written("Sales"), "crm/pt.json": written("Vendas"), "crm/es-MX.json": written("Ventas"), "crm/more/fr.json": written("Ventes"),
		"desk/pt.json": `{"format": "aphel-config"}`,
	}))
	if err != nil {
		t.Fatal(err)
	}
	for locale, name := range map[string]string{"pt-BR": "Vendas", "pt": "Vendas", "es-MX": "Ventas", "es": "Sales", "fr": "Sales", "en-GB": "Sales"} {
		if found := read.Configuration[0].Name(locale); found != name {
			t.Errorf("%s: %s", locale, found)
		}
	}
	if found := read.Configuration[1].Name("en"); found != "desk" {
		t.Errorf("without a name: %s", found)
	}
	for _, content := range []string{"[]", "{", `{"format": "other"}`} {
		_, err := Read(zipped(t, map[string]string{File: head + "configuration = [\"crm\"]\n", "crm/en.json": content}))
		if !fault.Is(err, CodeInvalid) {
			t.Errorf("%s: %v", content, err)
		}
	}
}

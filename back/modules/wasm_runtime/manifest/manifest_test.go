package manifest

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"aphel/access"
	"aphel/fault"
	"aphel/payload"
)

func testHost() *Host {
	return &Host{
		Modules: []string{"people"}, Hooks: RecordHooks, Operations: []string{"people.find"},
		Points:          []OwnedPoint{{Owner: "dashboard", Key: "dashboard.widget"}},
		KnownPermission: func(permission access.Permission) bool { return permission == "people.read" },
		Holds:           func(*Manifest) []string { return nil },
		OperationOwner:  func(key string) string { return map[string]string{"people.find": "people"}[key] },
		OfOtherPlugins:  func(string) bool { return false },
	}
}

const head = "key = \"probe\"\nname = \"Probe\"\nversion = \"1.0.0\"\napi = 1\n"

func problems(t *testing.T, text string) []string {
	t.Helper()
	parsed, err := Parse(head + text)
	if err != nil {
		t.Fatal(err)
	}
	var failure *fault.Error
	if !errors.As(parsed.Check(testHost()), &failure) {
		return nil
	}
	var fields []string
	for _, violation := range failure.Fields {
		fields = append(fields, violation.Field+" "+violation.Message)
	}
	return fields
}

func TestProblemsNameTheField(t *testing.T) {
	for text, expected := range map[string]string{
		"requires = [\"nope.read\"]\n":                                             "requires[0] is not a known permission",
		"requires_aphel = \">=9\"\n":                                               "requires_aphel requires Aphel >=9, this is 0.1.1",
		"[[routes]]\nmethod = \"PULL\"\npath = \"/a\"\n":                           "routes[0].method must be one of GET, POST, PUT, PATCH, DELETE",
		"[http]\nallowed_hosts = [\"localhost\"]\n":                                "http.allowed_hosts[0] must be a lowercase host name such as api.example.com or *.example.com",
		"[[schedules]]\nname = \"a\"\ncron = \"x\"\n":                              "schedules[0].cron must be a cron expression with seconds (sec min hour day month weekday)",
		"[[settings]]\nkey = \"a\"\nlabel = \"A\"\ntype = \"select\"\n":            "settings[0].options is required for select settings",
		"[ui]\nlabel = \"P\"\n[ui.tokens.light]\nbackground = \"red\"\n":           "ui.tokens.light.background must be a hex, rgb(), hsl(), oklch() or oklab() color",
		"[[contribute]]\npoint = \"dashboard.other\"\nname = \"a\"\n":              "contribute[0].point dashboard does not offer the point dashboard.other",
		"[[provides.operations]]\nkey = \"people.find\"\ndescription = \"Find\"\n": "provides.operations[0].key is already provided by a built-in module",
		"[menu]\nown_entities = \"no\"\n":                                          "menu.own_entities must be one of visible, hidden",
	} {
		if found := problems(t, text); !slices.Equal(found, []string{expected}) {
			t.Errorf("%s\n%q", text, found)
		}
	}
}

func TestRemovedAndUnknownFields(t *testing.T) {
	for text, expected := range map[string]string{
		"conflicts_with = [\"people\"]\n": "`conflicts_with` was removed; provide the contract",
		"[menu]\nwide = true\n":           "unknown field `wide`",
		"[broken\n":                       "plugin.toml is invalid: ",
	} {
		if _, err := Parse(head + text); err == nil || !strings.Contains(err.Error(), expected) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestRoutesAndGrants(t *testing.T) {
	parsed, err := Parse(head + `
[[routes]]
method = "GET"
path = "/orders/{id}/lines"
[[permissions]]
key = "probe.run"
label = "Run"
grant_to = ["manager"]
[[role_presets]]
key = "manager"
label = "Manager"
scope = "team"
permissions = ["probe.run"]
`)
	if err != nil {
		t.Fatal(err)
	}
	if route, parameters := parsed.Route(Private, "GET", "orders/7/lines"); route == nil || parameters["id"] != "7" {
		t.Errorf("%v %v", route, parameters)
	}
	if route, _ := parsed.Route(Public, "GET", "orders/7/lines"); route != nil {
		t.Error("a private route answered as public")
	}
	if expected := []Grant{{"manager", "probe.run", access.Team}}; !reflect.DeepEqual(parsed.Grants(), expected) {
		t.Errorf("%v", parsed.Grants())
	}
}

func TestInterfaceStyles(t *testing.T) {
	parsed, err := Parse(head + "[ui]\nlabel = \"P\"\n[ui.tokens.light]\nbackground = \"#101828\"\nradius = \"0.5rem\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if css := parsed.UI.CSS(); !strings.Contains(css, "--background:") || !strings.Contains(css, "html:root:not([data-theme='dark'])") {
		t.Error(css)
	}
}

func TestPublishedPlugins(t *testing.T) {
	folder := os.Getenv("APHEL_TEST_PLUGINS")
	if folder == "" {
		t.Skip("APHEL_TEST_PLUGINS is not set")
	}
	found, err := filepath.Glob(filepath.Join(folder, "*", "plugin.toml"))
	if err != nil || len(found) == 0 {
		t.Fatal(found, err)
	}
	for _, path := range found {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := Parse(string(text))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		written, err := payload.Encode(parsed)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := Decode(written); err != nil || !reflect.DeepEqual(again, parsed) {
			t.Errorf("%s does not survive being stored: %v", path, err)
		}
	}
}

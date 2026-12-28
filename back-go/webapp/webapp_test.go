package webapp

import (
	"net/http/httptest"
	"strings"
	"testing"

	"aphel/organization"
)

func TestResolve(t *testing.T) {
	host := "www.example.com"
	onPath := &organization.SiteMount{BasePath: "/s"}
	onRoot := &organization.SiteMount{BasePath: "/"}
	onHost := &organization.SiteMount{BasePath: "/", Host: &host}
	for name, sample := range map[string]struct {
		path, host, app string
		site            *organization.SiteMount
		target          target
		prefix          string
	}{
		"recovery":              {"/_aphel/app/x", "", "/app", onRoot, toApp, recovery},
		"reserved":              {"/_aphel/sw.js", "", "", nil, toReserved, reserved},
		"root app":              {"/deals", "", "", nil, toApp, ""},
		"site below the app":    {"/s/page", "", "", onPath, toSite, "/s"},
		"not quite the site":    {"/sales", "", "", onPath, toApp, ""},
		"app below the site":    {"/app/x", "", "/app", onRoot, toApp, "/app"},
		"site on root":          {"/application", "", "/app", onRoot, toSite, ""},
		"site host wins ties":   {"/x", "WWW.example.com:443", "", onHost, toSite, ""},
		"another host":          {"/x", "app.example.com", "", onHost, toApp, ""},
		"root without anything": {"/", "app.example.com", "/app", onHost, toRoot, "/app/"},
		"outside":               {"/x", "", "/app", nil, nothing, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if found, prefix := resolve(sample.path, sample.host, sample.app, sample.site); found != sample.target || prefix != sample.prefix {
				t.Errorf("found %v %q", found, prefix)
			}
		})
	}
}

func TestUnderKeepsEscapes(t *testing.T) {
	inner, err := under(httptest.NewRequest("GET", "/app/a%2Fb?x=1", nil), "/app")
	if err != nil || inner.URL.EscapedPath() != "/a%2Fb" || inner.URL.Path != "/a/b" || inner.URL.RawQuery != "x=1" {
		t.Errorf("%v %v", inner.URL, err)
	}
	if inner, err = under(httptest.NewRequest("GET", "/app", nil), "/app"); err != nil || inner.URL.Path != "/" {
		t.Errorf("%v %v", inner.URL, err)
	}
}

func TestBrandEscapesWhatItWrites(t *testing.T) {
	brand := &Brand{Name: `<b>"Pão"</b>`, ThemeColor: "#112233", Meta: `{"a":"<x>"}`, Icons: []string{"/s", "/m", "/a?b&c"}}
	page := brand.Apply(`<head><title>Aphel</title><meta content="Aphel"><meta content="#4f46e5"><link href="/_aphel/apple-touch-icon.png">`)
	for _, expected := range []string{
		"<head><meta name=\"aphel-brand\" content=\"{&quot;a&quot;:&quot;&lt;x&gt;&quot;}\" />", "<title>&lt;b&gt;&quot;Pão&quot;&lt;/b&gt;</title>",
		`content="#112233"`, `href="/a?b&amp;c"`,
	} {
		if !strings.Contains(page, expected) {
			t.Errorf("%s is missing in %s", expected, page)
		}
	}
}

func TestIslandNames(t *testing.T) {
	for _, name := range []string{"", "../x", "A", strings.Repeat("a", 41)} {
		if _, found := Island(name, "a"); found {
			t.Errorf("%q was accepted", name)
		}
	}
}

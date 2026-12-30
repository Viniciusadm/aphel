package sitepack

import (
	"strings"
	"testing"

	"aphel/contracts/site"
)

func bundled(templates ...site.Template) *site.Bundle {
	return &site.Bundle{Owner: "blog", Templates: templates}
}

func TestReferencesToOwnAndBuiltinTemplates(t *testing.T) {
	bundle := bundled(
		site.Template{Name: "site/index.html", Source: `{% extends "layout.html" %}{% block content %}{% include 'site/_card.html' %}{% endblock %}`},
		site.Template{Name: "site/_card.html", Source: "<p>card</p>"},
		site.Template{Name: "site/theme/layout.html", Source: `<head>{% include "aphel/head.html" %}</head>{%- include "site/theme/_footer.html" -%}`},
		site.Template{Name: "site/theme/_footer.html", Source: "<footer></footer>"})
	if problems := Check(bundle); len(problems) > 0 {
		t.Error(problems)
	}
	bundle = bundled(site.Template{Name: "site/theme/layout.html", Source: `{% include "aphel/seo.html" %}{% include "site/_gone.html" %}{% include "maybe.html" ignore missing %}`})
	problems := Check(bundle)
	if len(problems) != 2 || !strings.Contains(problems[0], "aphel/seo.html") || !strings.Contains(problems[1], "site/_gone.html") {
		t.Error(problems)
	}
}

func TestPaths(t *testing.T) {
	path, err := ParsePath("/blog/{slug}/")
	if err != nil || path.Shape() != "/blog/{}" {
		t.Fatal(path, err)
	}
	if found, ok := path.Match("/blog/um-post"); !ok || found["slug"] != "um-post" {
		t.Error(found, ok)
	}
	if _, ok := path.Match("/blog/a/b"); ok {
		t.Error("matched a longer path")
	}
	if built, ok := path.Build(map[string]string{"slug": "a b/ç"}); !ok || built != "/blog/a%20b%2F%C3%A7" {
		t.Error(built, ok)
	}
	for _, wrong := range []string{"blog", "/_x", "/{Slug}", "/{a}/{a}", "/a/b/c/d/e/f/g/h/i", "/A"} {
		if _, err := ParsePath(wrong); err == nil {
			t.Errorf("accepted %s", wrong)
		}
	}
}

func TestPagesAreChecked(t *testing.T) {
	bundle := bundled(site.Template{Name: "site/post.html", Source: "x"})
	bundle.Exposures = []site.Exposure{{Entity: "blog.post", Fields: []string{"slug"}, Conditions: map[string]any{"state": "published"}}}
	bundle.Pages = []site.Page{
		{Key: "post", Path: "/{slug}", Template: "site/post.html", Source: site.Source{Kind: site.Record, Entity: "blog.post", MatchField: "slug"}},
		{Key: "list", Path: "/conta/x", Source: site.Source{Kind: site.List, Entity: "blog.post", PerPage: 90}},
	}
	bundle.CSP.Script = []string{"http://x.com"}
	problems := strings.Join(Check(bundle), "\n")
	for _, expected := range []string{"condition field state", "reserved for the customer account", "per_page must be between 1 and 50", "add site/templates/list.json", "must be an https origin"} {
		if !strings.Contains(problems, expected) {
			t.Errorf("missing %q in\n%s", expected, problems)
		}
	}
	if strings.Contains(problems, "site.pages post") {
		t.Error(problems)
	}
}

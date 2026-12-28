package pages

import (
	"slices"
	"strings"
	"testing"

	"aphel/contracts/site"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
)

const head = `key = "blog"
name = "Blog"
version = "1.0.0"
api = 1
[[entities]]
key = "post"
label = "Post"
label_plural = "Posts"
[[entities.fields]]
key = "name"
label = "Name"
type = "text"
[[entities.fields]]
key = "slug"
label = "Slug"
type = "text"
[[routes]]
method = "GET"
path = "/posts/{id}/likes"
site = true
[[routes]]
method = "GET"
path = "/private"
`

func built(t *testing.T, text string, files ...bundle.File) (*site.Bundle, []string) {
	t.Helper()
	parsed, err := manifest.Parse(head + text)
	if err != nil {
		t.Fatal(err)
	}
	return Bundle(parsed, "r1", files)
}

func page(more string) string {
	return "[[site.pages]]\nkey = \"post\"\npath = \"/posts/{slug}\"\ntemplate = \"site/post.html\"\n" + more
}

func TestPluginsWithoutASiteHaveNoBundle(t *testing.T) {
	if found, problems := built(t, ""); found != nil || problems != nil {
		t.Errorf("got %+v, %v", found, problems)
	}
}

func TestPagesHaveOneSource(t *testing.T) {
	for name, one := range map[string]struct{ text, problem string }{
		"a list without entity":     {page("[site.pages.list]\n"), "match, where and list need an entity"},
		"an entity without choice":  {page("entity = \"post\"\n"), "a page with an entity needs match"},
		"a match and a list":        {page("entity = \"post\"\nmatch = \"slug\"\n[site.pages.list]\n"), "use only one of match, where or list"},
		"data of a private route":   {page("data = \"/private\"\n"), "data /private is not a GET route with site = true"},
		"an entity of someone else": {"[[site.public]]\nentity = \"other\"\nfields = [\"name\"]\n", "other is not an entity of this plugin"},
		"a field that is not there": {"[[site.public]]\nentity = \"post\"\nfields = [\"id\", \"name\", \"price\"]\n", "price is not a field of the entity"},
	} {
		_, problems := built(t, one.text)
		if !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, one.problem) }) {
			t.Errorf("%s: %q", name, problems)
		}
	}
}

func TestSourcesBecomeWhatTheSiteReads(t *testing.T) {
	public := "[[site.public]]\nentity = \"post\"\nfields = [\"name\", \"slug\"]\n[site.public.where]\nslug = \"a\"\n"
	for name, one := range map[string]struct {
		text string
		kind site.Source
	}{
		"static": {"", site.Source{Kind: site.Static}},
		"record": {"entity = \"post\"\nmatch = \"slug\"\n", site.Source{Kind: site.Record, Entity: "blog.post", MatchField: "slug"}},
		"list":   {"entity = \"post\"\n[site.pages.list]\nper_page = 7\n", site.Source{Kind: site.List, Entity: "blog.post", PerPage: 7}},
		"huge":   {"entity = \"post\"\n[site.pages.list]\nper_page = 100000\n", site.Source{Kind: site.List, Entity: "blog.post", PerPage: site.MostPerPage + 1}},
		"single": {"entity = \"post\"\nwhere = { slug = \"home\" }\n", site.Source{Kind: site.Single, Entity: "blog.post"}},
	} {
		found, _ := built(t, public+page(one.text))
		if len(found.Pages) != 1 {
			t.Fatalf("%s: %d pages", name, len(found.Pages))
		}
		source := found.Pages[0].Source
		if source.Kind != one.kind.Kind || source.Entity != one.kind.Entity || source.MatchField != one.kind.MatchField || source.PerPage != one.kind.PerPage {
			t.Errorf("%s: %+v", name, source)
		}
		if exposed := found.Exposures; len(exposed) != 1 || exposed[0].Entity != "blog.post" || exposed[0].Conditions["slug"] != "a" {
			t.Errorf("%s: exposes %+v", name, exposed)
		}
	}
}

func TestDataOfAPageMayFillTheRoute(t *testing.T) {
	_, problems := built(t, page("data = \"/posts/{slug}/likes\"\n"))
	if slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, "is not a GET route") }) {
		t.Errorf("got %q", problems)
	}
}

func TestOnlyFilesOfTheSiteAreTemplates(t *testing.T) {
	var files []bundle.File
	for _, path := range []string{
		"site/post.html", "site/style.css", "site/other.css", "site/theme/styles.json", "site/theme/other.json", "site/blocks/a.json", "web/index.html",
		site.Islands + "/like.js", site.Islands + "/deep/like.js", site.Islands + "/like.css",
	} {
		files = append(files, bundle.File{Path: path, Content: []byte("x")})
	}
	files = append(files, bundle.File{Path: "site/broken.html", Content: []byte{0xff}})
	found, _ := built(t, "[site]\n", files...)
	var names []string
	for _, template := range found.Templates {
		names = append(names, template.Name)
	}
	if !slices.Equal(names, []string{"site/post.html", "site/style.css", "site/theme/styles.json", "site/blocks/a.json"}) {
		t.Errorf("the templates are %v", names)
	}
	if !slices.Equal(found.Islands, []string{"like"}) {
		t.Errorf("the islands are %v", found.Islands)
	}
}

func TestRoutesTellWhatBecomesPublic(t *testing.T) {
	parsed, err := manifest.Parse(head + "[site.csp]\nscript = [\"https://cdn.test\"]\n[[site.public]]\nentity = \"post\"\nfields = [\"name\", \"slug\"]\n" + page(""))
	if err != nil {
		t.Fatal(err)
	}
	found := Routes(parsed)
	for _, expected := range []string{"GET <site>/posts/{slug}", "GET /_aphel/site/api/blog/posts/{id}/likes", "site: blog.post (name, slug)"} {
		if !slices.Contains(found, expected) {
			t.Errorf("%q is not in %q", expected, found)
		}
	}
	if !slices.ContainsFunc(found, func(line string) bool {
		return strings.HasPrefix(line, "site csp: ") && strings.HasSuffix(line, " https://cdn.test")
	}) {
		t.Errorf("the policy is not in %q", found)
	}
	if len(found) != 4 {
		t.Errorf("tells %q", found)
	}
}

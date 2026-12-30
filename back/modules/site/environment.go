package site

import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"aphel/contracts/site"
	"aphel/sitepack"

	minijinja "github.com/mitsuhiko/minijinja/minijinja-go/v3"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

const (
	renderFuel         uint64 = 2_000_000
	notFoundTemplate          = "aphel/not_found.html"
	welcomeTemplate           = "aphel/welcome.html"
	errorTemplate             = "aphel/error.html"
	accountTemplate           = "aphel/account.html"
	searchTemplate            = "aphel/search.html"
	appearanceTemplate        = "aphel/appearance.html"
	queryTemplate             = "aphel/query_item.html"
)

//go:embed theme
var themeFiles embed.FS

func themeFile(name string) string {
	content, err := themeFiles.ReadFile("theme/" + name)
	if err != nil {
		panic(err)
	}
	return string(content)
}

var builtin = map[string]string{
	site.LayoutTemplate: "layout.html", appearanceTemplate: "appearance.html", site.PageTemplate: "template.html",
	notFoundTemplate: "not_found.html", welcomeTemplate: "welcome.html", searchTemplate: "search.html", errorTemplate: "error.html",
	site.HeadPartial: "head.html", site.IconsPartial: "icons.html", accountTemplate: "account.html",
	site.BlocksTemplate: "blocks/blocks.html", site.BlocksItems: "blocks/items.html", "aphel/site_macros.html": "blocks/site_macros.html",
	queryTemplate: "blocks/query_item.html", site.BlocksStyle: "blocks/style.html", site.BlocksMacros: "blocks/macros.html", site.BlocksIcons: "blocks/icons.html",
}

func builtinTemplates() map[string]string {
	found := map[string]string{}
	for name, file := range builtin {
		found[name] = themeFile(file)
	}
	kinds, err := fs.Glob(themeFiles, "theme/blocks/types/*.html")
	if err != nil {
		panic(err)
	}
	for _, file := range kinds {
		found[site.BlockTypes+"/"+path.Base(file)] = themeFile(strings.TrimPrefix(file, "theme/"))
	}
	return found
}

func baseEnvironment(theme string) *minijinja.Environment {
	environment, fuel := minijinja.NewEnvironment(), renderFuel
	environment.SetFuel(&fuel)
	environment.SetPathJoinCallback(func(name, parent string) string { return sitepack.JoinTemplate(name, parent, theme) })
	environment.AddGlobal("__site_theme", value.FromString(theme))
	environment.AddGlobal("__site_import_map", value.FromSafeString(`<script type="importmap">`+importMap+"</script>"))
	environment.AddGlobal("__site_frame_css", value.FromString(frameSheet()))
	environment.AddGlobal("__site_blocks_css", value.FromString(blocksSheet()))
	for name, source := range builtinTemplates() {
		if err := environment.AddTemplate(name, source); err != nil {
			panic(err)
		}
	}
	for name, filter := range filters {
		environment.AddFilter(name, filter)
	}
	for name, function := range functions {
		environment.AddFunction(name, function)
	}
	return environment
}

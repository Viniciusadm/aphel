package setup

import (
	"slices"
	"strings"

	"aphel/contracts/site"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/pages"
	"aphel/sitepack"
)

const (
	codeSiteInvalid  = "plugin_site_invalid"
	codeSiteConflict = "site_route_conflict"
)

func checkSite(plugin *bundle.Package, app *module.App, others []*manifest.Manifest) error {
	if _, problems := pages.Bundle(plugin.Manifest, "", plugin.Files); len(problems) > 0 {
		return fault.New(fault.Validation, codeSiteInvalid, strings.Join(problems, "; "))
	}
	reserved := module.Declared[module.PublicPath](app)
	for _, page := range shapes(plugin.Manifest) {
		first, _, _ := strings.Cut(strings.TrimLeft(page.path, "/"), "/")
		if slices.Contains(reserved, module.PublicPath(first)) {
			return fault.Newf(fault.Conflict, codeSiteConflict, "the site page %s uses /%s, reserved for public app pages", page.path, first)
		}
		if page.shape == site.HomePath {
			continue
		}
		for _, other := range others {
			if other.Key != plugin.Manifest.Key && slices.ContainsFunc(shapes(other), func(known shaped) bool { return known.shape == page.shape }) {
				return fault.Newf(fault.Conflict, codeSiteConflict, "the site page %s is already served by the plugin %s", page.path, other.Key)
			}
		}
	}
	return nil
}

type shaped struct{ shape, path string }

func shapes(plugin *manifest.Manifest) []shaped {
	if plugin.Site == nil {
		return nil
	}
	var found []shaped
	for _, page := range plugin.Site.Pages {
		if page.Prefix != nil {
			continue
		}
		if parsed, err := sitepack.ParsePath(page.Path); err == nil {
			found = append(found, shaped{parsed.Shape(), page.Path})
		}
	}
	return found
}

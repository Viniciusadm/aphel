package site

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"

	"aphel/contracts/site"
	"aphel/modules/site/blocks"
	"aphel/modules/site/styles"

	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

func TestLanguagesOfAddresses(t *testing.T) {
	for path, wanted := range map[string][2]string{
		"/": {"", "/"}, "/en": {"en", "/"}, "/en/sobre": {"en", "/sobre"}, "/sobre": {"", "/sobre"}, "/fr/sobre": {"", "/fr/sobre"}, "/english": {"", "/english"},
	} {
		found, rest := languageAt("", path, []string{"en", "es"})
		if found.code != wanted[0] || rest != wanted[1] {
			t.Errorf("%s: %q %q", path, found.code, rest)
		}
	}
}

func TestRedirectAddresses(t *testing.T) {
	for source, wanted := range map[string]string{"/velho/": "/velho", " /a/b ": "/a/b"} {
		if found, err := checkedSource(source); err != nil || found != wanted {
			t.Errorf("%q: %q %v", source, found, err)
		}
	}
	for _, source := range []string{"velho", "/a?b", "/_aphel/x", "/api/x"} {
		if found, err := checkedSource(source); err == nil {
			t.Errorf("%q was accepted as %q", source, found)
		}
	}
	for _, target := range []string{"/a", "javascript:x", "//x.com"} {
		if _, err := checkedDestination(target, "/a"); err == nil {
			t.Errorf("%q was accepted", target)
		}
	}
	for _, target := range []string{"/b", "https://example.com/x"} {
		if _, err := checkedDestination(target, "/a"); err != nil {
			t.Errorf("%q: %v", target, err)
		}
	}
}

func TestLocalPreviewPaths(t *testing.T) {
	for path, wanted := range map[string]bool{"/sobre": true, "sobre": false, "//x": false, "/a\\b": false, "/" + strings.Repeat("a", 5000): false} {
		if _, valid := localPath(path); valid != wanted {
			t.Errorf("%.20q: %v", path, valid)
		}
	}
}

func TestTargets(t *testing.T) {
	const written = "record:site.page:0190a1b2-0000-7000-8000-000000000001"
	if found := parseTarget(written); found == nil || found.key() != written {
		t.Fatalf("%+v", found)
	}
	for _, written := range []string{"", "x", "site.page:1", "nope:site.page:1", "record:site.page:a b"} {
		if parseTarget(written) != nil {
			t.Errorf("%q was accepted", written)
		}
	}
}

func TestSettingsProblems(t *testing.T) {
	broken := func(change func(*SiteSettings)) int {
		settings := usualSettings()
		change(settings)
		return len(settings.problems())
	}
	long, url := strings.Repeat("x", longestTagline+1), "javascript:1"
	for name, change := range map[string]func(*SiteSettings){
		"language":  func(s *SiteSettings) { s.Languages = []string{"xx"} },
		"tagline":   func(s *SiteSettings) { s.Tagline = &long },
		"scrollbar": func(s *SiteSettings) { s.Scrollbar = "x" },
		"link":      func(s *SiteSettings) { s.Navigation = []NavigationItem{{ID: "a", Label: "a", URL: &url}} },
		"layout":    func(s *SiteSettings) { s.Footer.Layout = "x" },
	} {
		if broken(change) == 0 {
			t.Errorf("%s was accepted", name)
		}
	}
	if found := usualSettings().problems(); len(found) > 0 {
		t.Errorf("the usual settings are refused: %+v", found)
	}
}

func TestAccountAddresses(t *testing.T) {
	paths := accountPathsIn("pt-BR")
	if found, inside := paths.segments("/conta/senha/abc"); !inside || !slices.Equal(found, []string{"senha", "abc"}) {
		t.Errorf("%v %v", found, inside)
	}
	if _, inside := paths.segments("/contato"); inside {
		t.Error("another page was taken as the account")
	}
	if textAt(paths.addresses("/en"), "login") != "/en/conta/entrar" {
		t.Error("the prefix of the language was lost")
	}
	if normalEmail(" Bia@Example.com ") != "bia@example.com" || normalEmail("x") != "" {
		t.Error("the email was not normalized")
	}
}

func TestAppearanceValues(t *testing.T) {
	if _, err := checkedAppearance(object{"variation": "default", "sticky_header": true, "account_style": "plain"}); err != nil {
		t.Error(err)
	}
	for _, wrong := range []any{[]any{}, object{"nope": 1}, object{"sticky_header": "x"}, object{"account_style": "x"}, object{"styles": object{"colors": 1}}} {
		if _, err := checkedAppearance(wrong); err == nil {
			t.Errorf("%v was accepted", wrong)
		}
	}
}

func TestClaimsOfPages(t *testing.T) {
	bundles, err := ownPages{}.Bundles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	bundles = append(bundles, site.Bundle{Owner: "blog", Pages: []site.Page{
		{Key: "index", Path: "/", Prefix: &site.Prefix{Entity: "blog.blog", Field: "path"}},
		{Key: "shop", Path: "/loja/{slug}", Source: site.Source{Kind: site.Record, Entity: "shop.item", MatchField: "slug"}},
	}})
	segments, prefixed, literals := claimsOf(bundles)
	if !slices.Equal(segments, []claim{{pageEntity, "slug"}}) || !slices.Equal(prefixed, []claim{{"blog.blog", "path"}}) || !slices.Equal(literals, []string{"loja"}) {
		t.Errorf("%v %v %v", segments, prefixed, literals)
	}
	if !reservedSegment("conta") || !reservedSegment("api") || reservedSegment("sobre") {
		t.Error("reserved segments")
	}
}

func TestExportedThemes(t *testing.T) {
	for name, wanted := range map[string]string{"Meu Site!": "theme_meu_site", "***": "theme_site", strings.Repeat("a", 60): "theme_" + strings.Repeat("a", 40)} {
		if found := themeKey(name); found != wanted {
			t.Errorf("%q: %q", name, found)
		}
	}
	if !strings.Contains(themeManifest("theme_x", `A "B"`), `name = "Tema A \"B\""`) {
		t.Error("the name was not escaped")
	}
	found := portableStyles(object{
		"uploaded_fonts": object{"minha": object{"fallback": "serif"}},
		"families":       []any{object{"stack": "font:minha"}, object{"stack": "font:outra"}, object{"stack": "mono"}},
	})
	var stacks []string
	for _, family := range listAt(found, "families") {
		stacks = append(stacks, textAt(family, "stack"))
	}
	if !slices.Equal(stacks, []string{"transitional", "sans", "mono"}) || at(found, "uploaded_fonts") != nil {
		t.Errorf("%v", found)
	}
}

func TestResizedImages(t *testing.T) {
	var source bytes.Buffer
	if err := png.Encode(&source, image.NewRGBA(image.Rect(0, 0, 80, 40))); err != nil {
		t.Fatal(err)
	}
	small, err := resize(source.Bytes(), 20, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(small))
	if err != nil || config.Width != 20 || config.Height != 10 {
		t.Errorf("%+v %v", config, err)
	}
	if small, err = resize(source.Bytes(), 20, webpType); err != nil {
		t.Fatal(err)
	}
	if picture, kind, err := image.Decode(bytes.NewReader(small)); err != nil || kind != "webp" || picture.Bounds().Dx() != 20 {
		t.Errorf("%s %v", kind, err)
	}
}

func TestBlocks(t *testing.T) {
	clean, err := blocks.Normalize(`[{"type":"hero","title":"Olá","align":"nope","extra":1}]`)
	if err != nil || strings.Contains(clean, "extra") || !strings.Contains(clean, `"align":"center"`) {
		t.Errorf("%s %v", clean, err)
	}
	for _, wrong := range []string{"x", "{}", `[{"type":"hero","title":1}]`, `[{"type":"image","image":"x"}]`} {
		if _, err := blocks.Normalize(wrong); err == nil {
			t.Errorf("%s was accepted", wrong)
		}
	}
	for link, wanted := range map[string]bool{"/x": true, "https://a.b": true, "javascript:x": false} {
		if blocks.IsSafeLink(link) != wanted {
			t.Errorf("%s", link)
		}
	}
	if blocks.VideoOf("https://youtu.be/dQw4w9WgXcQ") == nil || blocks.VideoOf("https://example.com") != nil {
		t.Error("videos")
	}
}

func TestStyles(t *testing.T) {
	if _, err := styles.ValidateCSS("a{color:red}</style>"); err == nil {
		t.Error("a closing tag was accepted")
	}
	css := styles.Compile(styles.Resolve(styles.Default()))
	if !strings.Contains(css, "--site-color-base") || !strings.Contains(css, "--accent:var(--site-color-accent)") {
		t.Errorf("%.300s", css)
	}
}

func TestListWithoutConditions(t *testing.T) {
	marker, err := siteList(nil, []value.Value{value.FromString("blog"), value.FromString("post")}, named{"limit": value.FromInt(3)})
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := marker.AsString(); !strings.HasPrefix(text, markerStart) {
		t.Errorf("marker = %q", text)
	}
	if !absent(named{}["where"]) || absent(value.FromInt(0)) {
		t.Error("only a missing argument is absent")
	}
}

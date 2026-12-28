package webapp

import (
	"io"
	"io/fs"
	"net/http"
	"strings"

	"aphel/organization"
	"aphel/payload"
)

const (
	head        = "<head>"
	siteSurface = `<meta name="aphel-surface" content="site" />`
)

var attribute = strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")

type Brand struct {
	Name       string
	ThemeColor string
	Meta       string
	Icons      []string
}

type shell struct {
	prefix     string
	tools      string
	site       bool
	embeddable bool
}

func BrandOf(profile *organization.Profile) (*Brand, error) {
	meta, err := payload.Encode(profile.Brand)
	if err != nil {
		return nil, err
	}
	brand := &Brand{Name: profile.Brand.ProductName, ThemeColor: profile.ThemeColor(), Meta: string(meta)}
	if profile.Icon != nil {
		for _, size := range []int{32, 192, 180} {
			brand.Icons = append(brand.Icons, *iconPath(profile, size))
		}
	}
	return brand, nil
}

func (b *Brand) Apply(page string) string {
	name := attribute.Replace(b.Name)
	page = strings.Replace(page, head, head+`<meta name="aphel-brand" content="`+attribute.Replace(b.Meta)+`" />`, 1)
	replacements := []string{
		"<title>Aphel</title>", "<title>" + name + "</title>",
		`content="Aphel"`, `content="` + name + `"`,
		`content="` + organization.DefaultColor + `"`, `content="` + attribute.Replace(b.ThemeColor) + `"`,
	}
	if len(b.Icons) == 3 {
		replacements = append(replacements,
			`type="image/svg+xml" href="/_aphel/favicon.svg"`, `type="image/png" href="`+attribute.Replace(b.Icons[0])+`"`,
			`href="/_aphel/icon-192.png"`, `href="`+attribute.Replace(b.Icons[1])+`"`,
			`href="/_aphel/apple-touch-icon.png"`, `href="`+attribute.Replace(b.Icons[2])+`"`)
	}
	return strings.NewReplacer(replacements...).Replace(page)
}

func sendShell(w http.ResponseWriter, path, added string, brand *Brand, embeddable bool) {
	if looksLikeFile(path) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	index, err := fs.ReadFile(assets(), indexFile)
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, "frontend build not found; run `npm run build` in web/")
		return
	}
	page := strings.Replace(string(index), head, head+added, 1)
	if brand != nil {
		page = brand.Apply(page)
	}
	if !embeddable {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
	}
	send(w, textHTML, page)
}

func (s shell) serve(w http.ResponseWriter, r *http.Request, profile *organization.Profile) error {
	brand, err := BrandOf(profile)
	if err != nil {
		return err
	}
	added := `<meta name="aphel-base" content="` + s.prefix + `" /><meta name="aphel-public-base" content="` + attribute.Replace(s.tools) + `" />`
	if s.site {
		added += siteSurface
	}
	sendShell(w, r.URL.EscapedPath(), added, brand, s.site || s.embeddable)
	return nil
}

func ConsoleShell(w http.ResponseWriter, path string, brand *Brand) {
	sendShell(w, path, `<meta name="aphel-base" content="" /><meta name="aphel-surface" content="console" />`, brand, false)
}

func ConsoleAsset(w http.ResponseWriter, name string) {
	if name == manifestFile || name == workerFile {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	serveReserved(w, name, "", nil)
}

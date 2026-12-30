package site

import (
	"log/slog"
	"net/http"
	"strings"

	"aphel/contracts/site"
	"aphel/organization"
)

func crawlerText(w http.ResponseWriter, kind, body, etag string) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", hourly)
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(body))
}

func (v *visit) languageBases() ([][2]string, error) {
	profile, err := organization.Find(v.ctx)
	if err != nil {
		return nil, err
	}
	usual, base := "", strings.TrimRight(v.config.SiteBaseURL(), "/")
	if profile != nil {
		usual = profile.Locale
	}
	bases := [][2]string{{usual, base}}
	for _, language := range v.settings.Languages {
		if language != usual {
			bases = append(bases, [2]string{language, base + "/" + languageSlug(language)})
		}
	}
	return bases, nil
}

func (v *visit) sitemap() {
	const kind = "application/xml; charset=utf-8"
	if !v.settings.Indexing {
		notFound(v.w)
		return
	}
	key := "sitemap|" + strings.ToLower(v.r.Host) + "|" + v.mount + "|" + v.runtime.revision
	syncPages(v.ctx)
	if cached := cachedAt(v.ctx, key); cached != nil {
		crawlerText(v.w, kind, cached.html, cached.etag)
		return
	}
	bases, err := v.languageBases()
	if err == nil {
		var home *resolvedTarget
		if home, err = v.runtime.homeTarget(v.ctx, v.settings, ""); err != nil {
			home = nil
		}
		var found []address
		var tags []string
		if found, tags, err = v.runtime.addresses(v.ctx); err == nil {
			for index := range found {
				if home != nil && found[index].location == home.path {
					found[index].location = "/"
				}
			}
			page := newPage(sitemapXML(found, bases), "")
			keepPage(v.ctx, key, page, tags, entryLifetime)
			crawlerText(v.w, kind, page.html, page.etag)
			return
		}
	}
	slog.WarnContext(v.ctx, "could not build the sitemap", "error", err)
	v.w.WriteHeader(http.StatusServiceUnavailable)
}

func (v *visit) robots() {
	body := "User-agent: *\nDisallow: /\n"
	if v.settings.Indexing {
		body = "User-agent: *\nDisallow: /api/\nDisallow: /_aphel/app/\n"
		if app := v.config.AppPrefix(); app != "" {
			body += "Disallow: " + app + "/\n"
		}
		body += "\nSitemap: " + strings.TrimRight(v.config.SiteBaseURL(), "/") + site.SitemapPath + "\n"
	}
	crawlerText(v.w, "text/plain; charset=utf-8", body, "")
}

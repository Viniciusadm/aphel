package site

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aphel/contracts/site"
	"aphel/query"
)

const (
	feedItems   = 20
	feedCaching = "public, max-age=600"
	feedType    = "application/rss+xml; charset=utf-8"
)

type feedRequest struct {
	siteName, origin, prefix, locale, path, translation string
}

func feedDate(record object) string {
	moment, err := time.Parse(time.RFC3339Nano, firstText(record, publishedAt, "created_at"))
	if err != nil {
		return ""
	}
	return moment.Format("Mon, 2 Jan 2006 15:04:05 -0700")
}

func (s *siteRuntime) feed(ctx context.Context, found *foundRoute, wanted *feedRequest) (xml string, tags []string, err error) {
	source := found.page.Source
	exposure := s.exposure(found.owner, source.Entity)
	if source.Kind != site.List || !found.page.Feed || exposure == nil {
		return "", nil, nil
	}
	tags = []string{entityTag(source.Entity)}
	titles := []string{wanted.siteName}
	description := ""
	if found.prefix != nil {
		if name := firstText(found.prefix.record, "name", "title"); name != "" {
			titles = append(titles, name)
		}
		description = firstText(found.prefix.record, "description")
	}
	filters := found.prefix.restriction().filters()
	if found.page.Term != nil {
		term, err := findTerm(ctx, found.page.Term, found.parameters[site.TermParameter])
		if err != nil || term == nil {
			return "", nil, err
		}
		tags, titles = append(tags, termTags()...), append(titles, term.term.Name)
		filters = append([]query.Filter{anyOf(found.page.Term.Field, term.ids)}, filters...)
	}
	records, _, err := (&listing{exposure: exposure, filters: filters, sort: filledRaw(source.Sort), limit: feedItems, translation: wanted.translation}).run(ctx)
	if err != nil {
		return "", nil, err
	}
	if err := s.annotatePrefixes(ctx, source.Entity, records); err != nil {
		return "", nil, err
	}
	title, base := strings.Join(titles, " · "), wanted.origin+wanted.prefix
	if description == "" {
		description = title
	}
	var out strings.Builder
	out.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<rss version=\"2.0\" xmlns:atom=\"http://www.w3.org/2005/Atom\"><channel>" +
		"<title>" + escapeLetter(title) + "</title><link>" + escapeLetter(base+wanted.path) + "</link><description>" + escapeLetter(description) +
		"</description><language>" + escapeLetter(wanted.locale) + `</language><atom:link href="` +
		escapeLetter(base+strings.TrimRight(wanted.path, "/")+"/"+site.FeedSegment) + `" rel="self" type="application/rss+xml"/>`)
	for _, record := range records {
		if path := s.recordPath(source.Entity, record); path != "" {
			feedItem(&out, record, base, path)
		}
	}
	out.WriteString("</channel></rss>\n")
	return out.String(), tags, nil
}

func feedItem(out *strings.Builder, record object, base, path string) {
	title, link := firstText(record, "title", "name"), escapeLetter(base+path)
	if title == "" {
		title = path
	}
	out.WriteString("<item><title>" + escapeLetter(title) + "</title><link>" + link + `</link><guid isPermaLink="true">` + link + "</guid>")
	if description := firstText(record, "seo_description", "summary", "description"); description != "" {
		out.WriteString("<description>" + escapeLetter(description) + "</description>")
	}
	if date := feedDate(record); date != "" {
		out.WriteString("<pubDate>" + escapeLetter(date) + "</pubDate>")
	}
	if author := firstText(record, "byline"); author != "" {
		out.WriteString(`<dc:creator xmlns:dc="http://purl.org/dc/elements/1.1/">` + escapeLetter(author) + "</dc:creator>")
	}
	out.WriteString("</item>")
}

func (s *siteRuntime) serveFeed(w http.ResponseWriter, r *http.Request, found *foundRoute, wanted *feedRequest, key string) bool {
	send := func(xml string) {
		w.Header().Set("Content-Type", feedType)
		w.Header().Set("Cache-Control", feedCaching)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(xml))
	}
	if cached := cachedAt(r.Context(), key); cached != nil {
		send(cached.html)
		return true
	}
	xml, tags, err := s.feed(r.Context(), found, wanted)
	if err != nil {
		slog.ErrorContext(r.Context(), "could not render the site feed", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	}
	if xml == "" {
		return false
	}
	keepPage(r.Context(), key, newPage(xml, ""), tags, entryLifetime)
	send(xml)
	return true
}

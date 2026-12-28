package site

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"aphel/auth"
	"aphel/modules/site/blocks"
	"aphel/organization"
)

const (
	previewCookie  = "aphel_site_preview"
	previewMinutes = 30
	previewEnd     = "end"
	longestLocal   = 500
	endedPreview   = previewCookie + "=; Path=/; HttpOnly; SameSite=Lax; Max-Age=0"
)

type previewedRecord struct {
	kind string
	draft
}

type preview struct {
	theme  string
	look   *lookPreview
	record *previewedRecord
	design *designPreview
}

func (p *preview) draftFor(kind string) *draft {
	if p == nil || p.record == nil || p.record.kind != kind {
		return nil
	}
	return &p.record.draft
}

func (p *preview) showsRecord(kind, id string) bool {
	return p != nil && p.record != nil && p.record.kind == kind && p.record.id == id
}

func (p *preview) chosenDesign() *designPreview {
	if p == nil {
		return nil
	}
	return p.design
}

func (p *preview) chosenLook() *lookPreview {
	if p == nil {
		return nil
	}
	return p.look
}

func localPath(path string) (string, bool) {
	path = strings.TrimSpace(path)
	return path, onSite(path) && len(path) <= longestLocal && !hasControl(path) && !strings.Contains(path, `\`)
}

func startPreview(ctx context.Context, theme *string, record *previewedRecord, path *string) (string, error) {
	token, digest := auth.IssueToken()
	kept := storedPreview{theme: theme, path: path}
	if record != nil {
		fields, err := blocks.Encode(record.fields)
		if err != nil {
			return "", err
		}
		kept.kind, kept.record, kept.fields = &record.kind, &record.id, &fields
	}
	return token, createPreview(ctx, digest, kept)
}

func (s *storedPreview) preview() *preview {
	found := &preview{theme: filledRaw(s.theme)}
	if s.kind != nil && s.record != nil {
		found.record = &previewedRecord{*s.kind, draft{id: *s.record, fields: map[string]string{}}}
		written, _ := parsed(filledRaw(s.fields)).(object)
		for target := range written {
			found.record.fields[target] = textAt(written, target)
		}
	}
	return found
}

func activePreview(r *http.Request) *preview {
	token := cookieIn(r, previewCookie)
	if token == "" {
		return nil
	}
	stored, err := livePreview(r.Context(), auth.TokenDigest(token))
	if err != nil {
		slog.WarnContext(r.Context(), "could not read the site preview", "error", err)
	}
	if stored == nil {
		return nil
	}
	return stored.preview()
}

func previewLink(base, token string) string {
	return originOf(strings.TrimRight(base, "/")) + publicBase + "/preview/" + token
}

func redirectPreview(w http.ResponseWriter, r *http.Request, cookie, path string) {
	config, err := organization.Configuration(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	path, valid := localPath(path)
	if !valid {
		path = "/"
	}
	header := w.Header()
	header.Set("Location", strings.TrimRight(config.SiteBaseURL(), "/")+path)
	header.Set("Set-Cookie", cookie)
	header.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusSeeOther)
}

func servePreview(w http.ResponseWriter, r *http.Request, token string) {
	if token == previewEnd {
		redirectPreview(w, r, endedPreview, "/")
		return
	}
	if token == "" || len(token) > longestCookie {
		notFound(w)
		return
	}
	stored, err := livePreview(r.Context(), auth.TokenDigest(token))
	if err != nil {
		slog.WarnContext(r.Context(), "could not read the site preview", "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if stored == nil {
		redirectPreview(w, r, endedPreview, "/")
		return
	}
	config, err := organization.Configuration(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	secure := ""
	if config.SecureCookies() {
		secure = "; Secure"
	}
	path := "/"
	if stored.path != nil {
		path = *stored.path
	}
	redirectPreview(w, r, fmt.Sprintf("%s=%s; Path=/; HttpOnly; SameSite=Lax; Max-Age=%d%s", previewCookie, token, previewMinutes*60, secure), path)
}

func withBanner(html, theme, locale string, drafted bool) string {
	portuguese := strings.HasPrefix(locale, "pt")
	leave, label, script := "Leave", "Previewing the theme <strong>"+escapeLetter(theme)+"</strong>", ""
	if portuguese {
		leave, label = "Sair", "Pré-visualização do tema <strong>"+escapeLetter(theme)+"</strong>"
	}
	if drafted {
		script, label = `<script type="module" src="`+publicBase+`/preview.js"></script>`, "Previewing the draft"
		if portuguese {
			label = "Pré-visualização do rascunho"
		}
	}
	banner := script + `<div role="status" data-aphel-preview-banner style="position:fixed;left:50%;bottom:16px;transform:translateX(-50%);z-index:2147483647;background:#111827;color:#fff;padding:10px 18px;border-radius:999px;font:14px/1.4 system-ui,sans-serif;box-shadow:0 4px 16px rgba(0,0,0,.25)">` +
		label + ` · <a href="` + publicBase + "/preview/" + previewEnd + `" style="color:#fff;text-decoration:underline">` + leave + "</a></div>"
	if end := strings.LastIndex(html, "</body>"); end >= 0 {
		return html[:end] + banner + html[end:]
	}
	return html + banner
}

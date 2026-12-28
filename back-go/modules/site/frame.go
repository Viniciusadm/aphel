package site

import (
	"net/url"
	"slices"
	"strings"

	"aphel/modules/site/blocks"
)

type object = map[string]any

type prefixes struct {
	language string
	mount    string
	tools    []string
}

func (p *prefixes) forPath(path string) string {
	first, _, _ := strings.Cut(strings.TrimLeft(path, "/"), "/")
	if slices.Contains(p.tools, first) {
		return p.mount
	}
	return p.language
}

func (p *prefixes) link(address string) string {
	if strings.HasPrefix(address, "/") {
		return p.forPath(address) + address
	}
	return address
}

func isActive(path, current string) bool {
	return current == path || path != "/" && strings.HasPrefix(current, path+"/")
}

func (t *SiteTexts) labelOf(id, label string) string {
	if t != nil {
		if translated := strings.TrimSpace(t.Links[id]); translated != "" {
			return translated
		}
	}
	return strings.TrimSpace(label)
}

func (s *SiteSettings) textsIn(language string) *SiteTexts {
	if texts, known := s.Translations[language]; known {
		return &texts
	}
	return nil
}

func translated(base, translation *string) any {
	for _, candidate := range []string{filled(translation), filled(base)} {
		if candidate != "" {
			return candidate
		}
	}
	return nil
}

func (s *SiteSettings) shownTagline(texts *SiteTexts) any {
	if texts == nil {
		texts = &SiteTexts{}
	}
	return translated(s.Tagline, texts.Tagline)
}

func (s *SiteSettings) shownHeader(texts *SiteTexts, prefixes *prefixes) object {
	var cta any
	if s.Header.CTA != nil {
		if texts == nil {
			texts = &SiteTexts{}
		}
		cta = object{"label": translated(&s.Header.CTA.Label, texts.CTALabel), "url": prefixes.link(strings.TrimSpace(s.Header.CTA.URL))}
	}
	return object{"align": s.Header.Align, "cta": cta}
}

func linesOf(text any) []string {
	written, _ := text.(string)
	if written == "" {
		return []string{}
	}
	lines := strings.Split(strings.TrimSuffix(written, "\n"), "\n")
	for index := range lines {
		lines[index] = strings.TrimRight(lines[index], " \t\r\n")
	}
	return lines
}

func phoneLink(phone *string, scheme string) any {
	written := filled(phone)
	if written == "" {
		return nil
	}
	return object{"label": blocks.PhoneDisplay(written), "url": scheme + digitsOf(written)}
}

func (c *SiteContact) shown() any {
	var email, address any
	if written := filled(c.Email); written != "" {
		email = object{"label": written, "url": "mailto:" + written}
	}
	if written := filled(c.Address); written != "" {
		address = object{"lines": linesOf(written), "url": "https://www.google.com/maps/search/?api=1&query=" + formEncoded(written)}
	}
	phone, whatsapp := phoneLink(c.Phone, "tel:+"), phoneLink(c.WhatsApp, "https://wa.me/")
	if phone == nil && whatsapp == nil && email == nil && address == nil {
		return nil
	}
	return object{"phone": phone, "whatsapp": whatsapp, "email": email, "address": address}
}

func (s *SiteSettings) shownFooter(texts *SiteTexts, prefixes *prefixes, current string) object {
	footer := &s.Footer
	var footerText *string
	if texts != nil {
		footerText = texts.FooterText
	}
	text, contact := linesOf(translated(footer.Text, footerText)), footer.Contact.shown()
	social, links := []any{}, []any{}
	for _, link := range footer.Social {
		if known := networkOf(link.Network); known != nil {
			social = append(social, object{"network": known.key, "label": known.label, "url": strings.TrimSpace(link.URL)})
		}
	}
	for _, link := range footer.Links {
		address := strings.TrimSpace(link.URL)
		links = append(links, object{
			"label": texts.labelOf(link.ID, link.Label), "url": prefixes.link(address),
			"active": strings.HasPrefix(address, "/") && isActive(address, current),
		})
	}
	return object{
		"text": text, "contact": contact, "social": social, "links": links, "credit": footer.Credit, "layout": footer.Layout,
		"empty": len(text) == 0 && contact == nil && len(social) == 0 && len(links) == 0,
	}
}

func formEncoded(text string) string {
	encoded := url.QueryEscape(text)
	return strings.NewReplacer("~", "%7E", "%2A", "*").Replace(encoded)
}

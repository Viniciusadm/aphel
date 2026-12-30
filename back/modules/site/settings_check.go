package site

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/fault"
)

func digitsOf(phone string) string {
	return strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' {
			return letter
		}
		return -1
	}, phone)
}

func validPhone(phone string) bool {
	digits := len(digitsOf(phone))
	return digits >= fewestDigits && digits <= mostDigits && strings.Trim(phone, "0123456789 +().-") == "" &&
		!strings.ContainsFunc(phone, func(letter rune) bool { return !strings.ContainsRune("0123456789 +().-", letter) })
}

func blank(letter rune) bool { return unicode.IsSpace(letter) || unicode.IsControl(letter) }

func validEmail(email string) bool {
	local, domain, found := strings.Cut(email, "@")
	return found && utf8.RuneCountInString(email) <= longestEmail && local != "" && strings.Contains(domain, ".") &&
		!strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".") && !strings.Contains(domain, "@") &&
		!strings.ContainsFunc(email, func(letter rune) bool { return blank(letter) || strings.ContainsRune("<>\"'", letter) })
}

func httpsHost(address string) string {
	rest, secure := strings.CutPrefix(address, "https://")
	if !secure {
		return ""
	}
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	if strings.ContainsAny(rest, "@:") {
		return ""
	}
	return strings.ToLower(rest)
}

func (l *SocialLink) valid() bool {
	known, address := networkOf(l.Network), strings.TrimSpace(l.URL)
	if known == nil {
		return false
	}
	host := httpsHost(address)
	return host != "" && validLink(address) && slices.ContainsFunc(known.domains, func(domain string) bool {
		return host == domain || strings.HasSuffix(host, "."+domain)
	})
}

func onSite(address string) bool {
	return strings.HasPrefix(address, "/") && !strings.HasPrefix(address, "//")
}

func validLink(address string) bool {
	external := strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")
	return (onSite(address) || external) && len(address) <= longestURL && !strings.ContainsFunc(address, blank)
}

func validID(id string) bool {
	return id != "" && len(id) <= longestID && !strings.ContainsFunc(id, func(letter rune) bool {
		return (letter < 'a' || letter > 'z') && (letter < '0' || letter > '9') && letter != '_' && letter != '-'
	})
}

func (l *SiteLink) valid() bool {
	label := strings.TrimSpace(l.Label)
	return validID(l.ID) && label != "" && utf8.RuneCountInString(label) <= longestLabel && validLink(strings.TrimSpace(l.URL))
}

func (n *NavigationItem) problem(nested bool) string {
	label, target, address := strings.TrimSpace(n.Label), filled(n.Target), filled(n.URL)
	switch {
	case !validID(n.ID):
		return n.ID + " needs an id of lowercase letters, digits, - or _"
	case utf8.RuneCountInString(label) > longestLabel:
		return fmt.Sprintf("%s: the label has at most %d characters", n.ID, longestLabel)
	case target != "" && address != "":
		return n.ID + ": choose a page or an address, not both"
	case target != "" && (len(target) > longestTarget || parseTarget(target) == nil):
		return n.ID + ": unknown page"
	case address != "" && (!validLink(address) || label == ""):
		return n.ID + ": needs a label and a site path (/page) or an address starting with https://"
	case target == "" && address == "" && (label == "" || len(n.Children) == 0):
		return n.ID + ": a group without a page or address needs a label and items"
	case nested && len(n.Children) > 0:
		return n.ID + ": items nest only one level"
	case len(n.Children) > mostChildren:
		return fmt.Sprintf("%s: at most %d items in a group", n.ID, mostChildren)
	}
	for index := range n.Children {
		if problem := n.Children[index].problem(true); problem != "" {
			return problem
		}
	}
	return ""
}

func navigationProblem(items []NavigationItem) string {
	if len(items) > mostNavigation {
		return fmt.Sprintf("must have at most %d items", mostNavigation)
	}
	seen := map[string]bool{}
	for _, item := range everyItem(items) {
		if seen[item.ID] {
			return item.ID + " is repeated"
		}
		seen[item.ID] = true
	}
	for index := range items {
		if problem := items[index].problem(false); problem != "" {
			return problem
		}
	}
	return ""
}

func tooLong(value *string, most int) bool {
	return value != nil && utf8.RuneCountInString(*value) > most
}

func atMost(most int) string { return fmt.Sprintf("must have at most %d characters", most) }

func when(wrong bool, problem string) string {
	if wrong {
		return problem
	}
	return ""
}

func oneOf(value string, options []string) string {
	return when(!slices.Contains(options, value), "must be one of "+strings.Join(options, ", "))
}

func (s *SiteSettings) problems() []fault.Violation {
	var problems fault.Problems
	problems.Check("site.tagline", when(tooLong(s.Tagline, longestTagline), atMost(longestTagline)))
	unknown := slices.ContainsFunc(s.Languages, func(language string) bool { return !slices.Contains(siteLanguages, language) })
	problems.Check("site.languages", when(len(s.Languages) > mostLanguages || unknown, fmt.Sprintf("must have at most %d of %s", mostLanguages, strings.Join(siteLanguages, ", "))))
	problems.Check("site.navigation", navigationProblem(s.Navigation))
	problems.Check("site.scrollbar", oneOf(s.Scrollbar, scrollbarStyles))
	misplaced := s.Home != nil && (len(*s.Home) > longestTarget || parseTarget(*s.Home) == nil)
	problems.Check("site.home", when(misplaced, "must be a page or record of the site"))
	return append(problems, s.frameProblems()...)
}

func (s *SiteSettings) frameProblems() []fault.Violation {
	var problems fault.Problems
	problems.Check("site.header.align", oneOf(s.Header.Align, headerAlignments))
	problems.Check("site.footer.layout", oneOf(s.Footer.Layout, footerLayouts))
	if cta := s.Header.CTA; cta != nil {
		label := strings.TrimSpace(cta.Label)
		wrong := label == "" || utf8.RuneCountInString(label) > longestCTA || !validLink(strings.TrimSpace(cta.URL))
		problems.Check("site.header.cta", when(wrong, fmt.Sprintf("needs a text of up to %d characters and a site path (/page) or an address starting with https://", longestCTA)))
	}
	s.Footer.check(&problems)
	for _, language := range sortedKeys(s.Translations) {
		if !slices.Contains(s.Languages, language) {
			problems.Check("site.translations", language+" is not an active site language")
			continue
		}
		texts := s.Translations[language]
		texts.check(&problems, "site.translations."+language+".")
	}
	return problems
}

func (f *SiteFooter) check(problems *fault.Problems) {
	problems.Check("site.footer.text", when(tooLong(f.Text, longestFooter), atMost(longestFooter)))
	digits := fmt.Sprintf("must have from %d to %d digits with the country code", fewestDigits, mostDigits)
	for _, contact := range []struct {
		name  string
		phone *string
	}{{"phone", f.Contact.Phone}, {"whatsapp", f.Contact.WhatsApp}} {
		phone := filled(contact.phone)
		problems.Check("site.footer.contact."+contact.name, when(phone != "" && !validPhone(phone), digits))
	}
	email := filled(f.Contact.Email)
	problems.Check("site.footer.contact.email", when(email != "" && !validEmail(email), "is not a valid e-mail address"))
	problems.Check("site.footer.contact.address", when(tooLong(f.Contact.Address, longestAddress), atMost(longestAddress)))
	var keys []string
	for _, known := range networks {
		keys = append(keys, known.key)
	}
	unsafe := slices.ContainsFunc(f.Social, func(link SocialLink) bool { return !link.valid() })
	problems.Check("site.footer.social", when(len(f.Social) > mostSocial || unsafe, fmt.Sprintf(
		"must have at most %d links, each an address starting with https:// on the site of its network (%s)", mostSocial, strings.Join(keys, ", "))))
	seen := map[string]bool{}
	wrong := slices.ContainsFunc(f.Links, func(link SiteLink) bool {
		repeated := seen[link.ID]
		seen[link.ID] = true
		return repeated || !link.valid()
	})
	problems.Check("site.footer.links", when(len(f.Links) > mostFooterLinks || wrong, fmt.Sprintf(
		"must have at most %d links with a unique id, a label of up to %d characters and a site path (/page) or an address starting with https://", mostFooterLinks, longestLabel)))
}

func (t *SiteTexts) check(problems *fault.Problems, place string) {
	problems.Check(place+"tagline", when(tooLong(t.Tagline, longestTagline), atMost(longestTagline)))
	problems.Check(place+"footer_text", when(tooLong(t.FooterText, longestFooter), atMost(longestFooter)))
	problems.Check(place+"cta_label", when(tooLong(t.CTALabel, longestCTA), atMost(longestCTA)))
	long := len(t.Links) > mostLinks+mostFooterLinks
	for _, label := range t.Links {
		long = long || utf8.RuneCountInString(label) > longestLabel
	}
	problems.Check(place+"links", when(long, fmt.Sprintf("labels must have at most %d characters", longestLabel)))
}

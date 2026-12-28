package site

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/organization"
	orgsettings "aphel/organization/settings"
	"aphel/payload"
)

const (
	longestTagline  = 160
	mostLanguages   = 5
	mostNavigation  = 30
	mostChildren    = 15
	longestTarget   = 200
	longestFooter   = 500
	mostFooterLinks = 8
	mostSocial      = 8
	longestAddress  = 200
	longestEmail    = 200
	longestCTA      = 40
	fewestDigits    = 8
	mostDigits      = 15
	mostLinks       = mostNavigation + mostNavigation*mostChildren
	longestID       = 40
	longestLabel    = 60
	longestURL      = 500
)

var (
	siteLanguages    = []string{"pt-BR", "en", "es", "fr", "de", "it"}
	headerAlignments = []string{"theme", "left", "center"}
	footerLayouts    = []string{"theme", "columns", "center"}
	scrollbarStyles  = []string{"default", "themed"}
	positionShape    = regexp.MustCompile(` at line \d+ column \d+$`)
)

type network struct {
	key, label string
	domains    []string
}

var networks = []network{
	{"instagram", "Instagram", []string{"instagram.com"}},
	{"facebook", "Facebook", []string{"facebook.com", "fb.com"}},
	{"whatsapp", "WhatsApp", []string{"wa.me", "whatsapp.com"}},
	{"youtube", "YouTube", []string{"youtube.com", "youtu.be"}},
	{"tiktok", "TikTok", []string{"tiktok.com"}},
	{"linkedin", "LinkedIn", []string{"linkedin.com"}},
	{"x", "X", []string{"x.com", "twitter.com"}},
}

func networkOf(key string) *network {
	for index := range networks {
		if networks[index].key == key {
			return &networks[index]
		}
	}
	return nil
}

type SiteSettings struct {
	Indexing     bool                 `json:"indexing,default"`
	Accounts     bool                 `json:"accounts,default"`
	Theme        *string              `json:"theme"`
	Tagline      *string              `json:"tagline"`
	Navigation   []NavigationItem     `json:"navigation,default"`
	Languages    []string             `json:"languages,default"`
	LinkPeople   bool                 `json:"link_people,default"`
	PeopleOwner  *string              `json:"people_owner"`
	Home         *string              `json:"home"`
	Scrollbar    string               `json:"scrollbar,default"`
	Header       SiteHeader           `json:"header,default"`
	Footer       SiteFooter           `json:"footer,default"`
	Translations map[string]SiteTexts `json:"translations,default"`
}

func (s *SiteSettings) Defaults() { s.Indexing, s.Scrollbar = true, scrollbarStyles[0] }

type SiteHeader struct {
	Align string   `json:"align,default"`
	CTA   *SiteCta `json:"cta"`
}

func (h *SiteHeader) Defaults() { h.Align = headerAlignments[0] }

type SiteCta struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type SiteFooter struct {
	Text    *string      `json:"text"`
	Contact SiteContact  `json:"contact,default"`
	Social  []SocialLink `json:"social,default"`
	Links   []SiteLink   `json:"links,default"`
	Credit  bool         `json:"credit,default"`
	Layout  string       `json:"layout,default"`
}

func (f *SiteFooter) Defaults() { f.Credit, f.Layout = true, footerLayouts[0] }

type SiteContact struct {
	Phone    *string `json:"phone"`
	WhatsApp *string `json:"whatsapp"`
	Email    *string `json:"email"`
	Address  *string `json:"address"`
}

type SocialLink struct {
	Network string `json:"network"`
	URL     string `json:"url"`
}

type SiteTexts struct {
	Tagline    *string           `json:"tagline"`
	FooterText *string           `json:"footer_text"`
	CTALabel   *string           `json:"cta_label"`
	Links      map[string]string `json:"links,default"`
}

type SiteLink struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	URL   string `json:"url"`
}

type NavigationItem struct {
	ID       string           `json:"id"`
	Label    string           `json:"label,default"`
	Target   *string          `json:"target"`
	URL      *string          `json:"url"`
	Children []NavigationItem `json:"children,default"`
}

func languageSlug(language string) string { return strings.ToLower(language) }

func filled(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func usualSettings() *SiteSettings {
	settings := new(SiteSettings)
	if err := payload.Decode([]byte("{}"), settings); err != nil {
		panic(err)
	}
	return settings
}

func settingsIn(config *organization.Config) *SiteSettings {
	written, err := payload.Encode(config.Extensions[site.Key])
	settings := new(SiteSettings)
	if err != nil || payload.Decode(written, settings) != nil {
		return usualSettings()
	}
	return settings
}

func settingsOf(ctx context.Context) (*organization.Config, *SiteSettings, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return nil, nil, err
	}
	return config, settingsIn(config), nil
}

func everyItem(items []NavigationItem) (all []*NavigationItem) {
	for index := range items {
		all = append(all, &items[index])
		for child := range items[index].Children {
			all = append(all, &items[index].Children[child])
		}
	}
	return all
}

type configuration struct{}

func (configuration) Default() (string, any) {
	written, err := payload.Encode(usualSettings())
	if err != nil {
		return site.Key, nil
	}
	return site.Key, json.RawMessage(written)
}

func (configuration) Check(values map[string]any) []fault.Violation {
	value, present := values[site.Key]
	if !present {
		return nil
	}
	settings := new(SiteSettings)
	written, err := payload.Encode(value)
	if err == nil {
		err = payload.Decode(written, settings)
	}
	if err != nil {
		return []fault.Violation{misread(err)}
	}
	return settings.problems()
}

func misread(err error) fault.Violation {
	var found *fault.Error
	if errors.As(err, &found) && len(found.Fields) > 0 {
		return fault.Violation{Field: site.Key + "." + found.Fields[0].Field, Message: "invalid value: " + positionShape.ReplaceAllString(found.Fields[0].Message, "")}
	}
	message := strings.TrimPrefix(err.Error(), "invalid JSON body: ")
	return fault.Violation{Field: site.Key, Message: "invalid value: " + positionShape.ReplaceAllString(message, "")}
}

func saveSettings(ctx context.Context, settings *SiteSettings) error {
	circumstances := change.From(ctx)
	circumstances.IP = nil
	if err := orgsettings.SaveExtension(change.With(ctx, circumstances), site.Key, settings); err != nil {
		return err
	}
	if err := invalidate(ctx, everyTag); err != nil {
		return err
	}
	forgetPages(ctx)
	return nil
}

func requireManage(ctx context.Context) error { return access.Require(ctx, access.SettingsManage) }

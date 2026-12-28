package settings

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/database"
	"aphel/fault"
	"aphel/organization"
	"aphel/payload"
	"aphel/tenant"
)

const (
	EventProfile       = "organization.updated"
	ProfileDescription = "The organization settings changed (`data` has `changed_fields` and the current `currency`; `previous_currency` when the base currency changed)"

	longestName      = 140
	longestTimezone  = 64
	invalidSettings  = "invalid organization settings"
	updateStatement  = "UPDATE organization_settings SET name = ?, primary_color = ?, locale = ?, timezone = ?, currency = ?, logo_file_id = ?, logo_dark_file_id = ?, icon_file_id = ?, login_image_file_id = ?, branding = ? WHERE id = 1"
	currencyPattern  = `^[A-Z]{3}$`
	colorPattern     = `^#[0-9a-f]{6}$`
	longestProduct   = 40
	longestShort     = 20
	longestLogin     = 160
	longestSignature = 120
)

var (
	locales       = []string{"pt-BR", "en"}
	currencyShape = regexp.MustCompile(currencyPattern)
	colorShape    = regexp.MustCompile(colorPattern)
)

type profileUpdate struct {
	Name         string                   `json:"name"`
	PrimaryColor *string                  `json:"primary_color"`
	Locale       string                   `json:"locale"`
	Timezone     string                   `json:"timezone"`
	Currency     string                   `json:"currency"`
	Logo         payload.Optional[string] `json:"logo_file_id"`
	LogoDark     payload.Optional[string] `json:"logo_dark_file_id"`
	Icon         payload.Optional[string] `json:"icon_file_id"`
	LoginImage   payload.Optional[string] `json:"login_image_file_id"`
	Texts        *organization.Texts      `json:"branding"`
}

type snapshot struct {
	*organization.Profile
	Brand any `json:"brand,omitempty"`
}

func currentProfile(ctx context.Context) (*organization.Profile, error) {
	found, err := organization.Find(ctx)
	if err == nil && found == nil {
		return nil, fault.New(fault.NotFound, "", "organization was not found")
	}
	return found, err
}

func updateProfile(ctx context.Context, wanted profileUpdate) (*organization.Profile, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	current, err := currentProfile(ctx)
	if err != nil {
		return nil, err
	}
	next, err := wanted.over(ctx, *current)
	if err != nil {
		return nil, err
	}
	changes, err := change.Between(snapshot{Profile: current}, snapshot{Profile: next})
	if err != nil || len(changes) == 0 {
		return current, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return saveProfile(ctx, tx, current, next, changes) })
	if err != nil {
		return nil, err
	}
	organization.ConfigurationChanged(ctx)
	return currentProfile(ctx)
}

func saveProfile(ctx context.Context, tx *database.Tx, previous, next *organization.Profile, changes []change.Field) error {
	texts, err := database.JSON(next.Texts)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, updateStatement, next.Name, next.PrimaryColor, next.Locale, next.Timezone, next.Currency,
		next.Logo, next.LogoDark, next.Icon, next.LoginImage, texts)
	if err != nil {
		return err
	}
	sent := struct {
		Fields   []string `json:"changed_fields"`
		Currency string   `json:"currency"`
		Previous string   `json:"previous_currency,omitempty"`
	}{Fields: names(changes), Currency: next.Currency}
	if previous.Currency != next.Currency {
		sent.Previous = previous.Currency
	}
	return change.Record(ctx, tx, change.Mutation{Record: organization.Ref(), Type: EventProfile, Payload: sent, Changes: changes})
}

func names(changes []change.Field) []string {
	found := make([]string, len(changes))
	for index, changed := range changes {
		found[index] = changed.Field
	}
	return found
}

func (u *profileUpdate) over(ctx context.Context, next organization.Profile) (*organization.Profile, error) {
	var problems fault.Problems
	next.Name = strings.TrimSpace(u.Name)
	problems.Check("name", NameProblem(next.Name))
	next.PrimaryColor = trimmed(u.PrimaryColor, strings.ToLower)
	if next.PrimaryColor != nil && !colorShape.MatchString(*next.PrimaryColor) {
		problems.Check("primary_color", "must be a color like "+organization.DefaultColor)
	}
	preferences := Preferences{u.Locale, u.Timezone, u.Currency}.Tidy(&problems)
	next.Locale, next.Timezone, next.Currency = preferences.Locale, preferences.Timezone, preferences.Currency
	if u.Texts != nil {
		next.Texts = tidyTexts(*u.Texts, &problems)
	}
	if err := u.images(ctx, &next, &problems); err != nil {
		return nil, err
	}
	return &next, problems.Failure(invalidSettings)
}

type Preferences struct{ Locale, Timezone, Currency string }

func (p Preferences) Tidy(problems *fault.Problems) Preferences {
	tidied := Preferences{strings.TrimSpace(p.Locale), strings.TrimSpace(p.Timezone), strings.ToUpper(strings.TrimSpace(p.Currency))}
	if !slices.Contains(locales, tidied.Locale) {
		problems.Check("locale", "is not supported")
	}
	if !knownTimezone(tidied.Timezone) {
		problems.Check("timezone", "must be an IANA time zone")
	}
	if !currencyShape.MatchString(tidied.Currency) {
		problems.Check("currency", "must be an ISO 4217 code")
	}
	return tidied
}

func NameProblem(name string) string {
	if letters := utf8.RuneCountInString(name); letters == 0 || letters > longestName {
		return fmt.Sprintf("must have between 1 and %d characters", longestName)
	}
	return ""
}

func knownTimezone(name string) bool {
	if name == "" || name == "Local" || len(name) > longestTimezone {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

func trimmed(value *string, tidy func(string) string) *string {
	if value == nil {
		return nil
	}
	text := tidy(strings.TrimSpace(*value))
	if text == "" {
		return nil
	}
	return &text
}

func asWritten(text string) string { return text }

func tidyTexts(texts organization.Texts, problems *fault.Problems) organization.Texts {
	for _, limited := range []struct {
		name    string
		text    **string
		longest int
	}{
		{"product_name", &texts.ProductName, longestProduct},
		{"short_name", &texts.ShortName, longestShort},
		{"login_tagline", &texts.LoginTagline, longestLogin},
		{"login_subline", &texts.LoginSubline, longestLogin},
		{"email_signature", &texts.EmailSignature, longestSignature},
	} {
		text := trimmed(*limited.text, asWritten)
		if *limited.text = text; text == nil {
			continue
		}
		if utf8.RuneCountInString(*text) > limited.longest || strings.ContainsFunc(*text, unicode.IsControl) {
			problems.Check("branding."+limited.name, fmt.Sprintf("must have at most %d characters on one line", limited.longest))
		}
	}
	return texts
}

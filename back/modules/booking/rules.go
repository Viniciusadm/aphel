package booking

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aphel/clock"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/fields"
	"aphel/native"
	"aphel/worktime"
)

const (
	leastDuration   = 5
	mostDuration    = 480
	mostInterval    = 240
	mostNotice      = 43_200
	mostPerDay      = 50
	mostBuffer      = 240
	mostHorizon     = 365
	mostQuestions   = 10
	longestLabel    = 200
	longestAnswer   = 2000
	longestName     = 140
	longestAbout    = 2000
	longestPlace    = 500
	longestGuest    = 200
	longestReason   = 500
	longestLocale   = 10
	leastSlug       = 3
	longestSlug     = 80
	longestKey      = 40
	slugAttempts    = 5
	usualSlug       = "agenda"
	invalidSettings = "invalid booking settings"
)

var (
	reservedSlugs = []string{"manage", "public"}
	reservedKeys  = []string{"name", "email", "website"}
	mappedFields  = []string{"phone", "mobile", "job_title", "notes", "address_city", "address_state", "address_country"}
	mappedKinds   = []string{"text", "long_text", "url", "email", "phone"}
	slugShape     = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	keyShape      = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	plainLetters  = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "ì", "i", "î", "i", "ï", "i",
		"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n")
	outsideSlug = regexp.MustCompile(`[^a-z0-9]+`)
)

type contactField struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Custom bool   `json:"is_custom"`
}

func contactFields(ctx context.Context) ([]contactField, error) {
	entity, err := native.EntityOf(ctx, people.Record)
	if err != nil {
		return nil, err
	}
	set, err := fields.All(ctx, entity)
	if err != nil {
		return nil, err
	}
	options := []contactField{}
	for _, name := range mappedFields {
		if known := set.Active(name); known != nil {
			options = append(options, contactField{name, known.Label, false})
		}
	}
	for index := range set.Fields {
		known := &set.Fields[index]
		if known.Custom() && known.Definition.Active && slices.Contains(mappedKinds, known.TypeName()) {
			options = append(options, contactField{known.Key, known.Label, true})
		}
	}
	return options, nil
}

type checking struct{ fault.Problems }

func (c *checking) between(field string, value, least, most uint32) uint32 {
	if value < least || value > most {
		c.Check(field, fmt.Sprintf("must be between %d and %d", least, most))
	}
	return value
}

func (c *checking) optional(field string, written *string, longest int) *string {
	if written == nil {
		return nil
	}
	text := strings.TrimSpace(*written)
	if text == "" {
		return nil
	}
	if utf8.RuneCountInString(text) > longest {
		c.Check(field, fmt.Sprintf("must have at most %d characters", longest))
		return nil
	}
	return &text
}

func (c *checking) text(field, written string, longest int) (string, bool) {
	if strings.TrimSpace(written) == "" {
		c.Check(field, "must not be empty")
		return "", false
	}
	text := c.optional(field, &written, longest)
	if text == nil {
		return "", false
	}
	return *text, true
}

func validSlug(slug string) bool {
	return len(slug) >= leastSlug && len(slug) <= longestSlug && slugShape.MatchString(slug) && !slices.Contains(reservedSlugs, slug)
}

func (c *checking) slug(written string) string {
	slug := strings.ToLower(strings.TrimSpace(written))
	if !validSlug(slug) {
		c.Check("slug", fmt.Sprintf("must have %d to %d lowercase letters, digits or single dashes", leastSlug, longestSlug))
	}
	return slug
}

func slugify(written string) string {
	slug := strings.TrimLeft(outsideSlug.ReplaceAllString(plainLetters.Replace(strings.ToLower(strings.TrimSpace(written))), "-"), "-")
	slug = strings.TrimRight(slug, "-")
	return strings.TrimRight(slug[:min(len(slug), longestSlug-7)], "-")
}

func (r *availabilityRequest) apply(known *agenda) error {
	var c checking
	if r.Timezone != nil {
		zone, valid := clock.Zone(*r.Timezone)
		if !valid {
			c.Check("timezone", "must be an IANA time zone such as America/Sao_Paulo")
		}
		known.zone = zone
	}
	if r.Weekly != nil {
		known.weekly = worktime.Check("weekly_hours", *r.Weekly, &c.Problems)
	}
	if r.Notice != nil {
		known.notice = c.between("min_notice_minutes", *r.Notice, 0, mostNotice)
	}
	if r.PerDay.Set {
		known.perDay = r.PerDay.Value
		if known.perDay != nil {
			c.between("max_per_day", *known.perDay, 1, mostPerDay)
		}
	}
	if r.Before != nil {
		known.before = c.between("buffer_before_minutes", *r.Before, 0, mostBuffer)
	}
	if r.After != nil {
		known.after = c.between("buffer_after_minutes", *r.After, 0, mostBuffer)
	}
	if r.Horizon != nil {
		known.horizon = c.between("horizon_days", *r.Horizon, 1, mostHorizon)
	}
	return c.Failure(invalidSettings)
}

func questionKey(label string, index int) string {
	key := strings.ReplaceAll(slugify(label), "-", "_")
	if key == "" {
		return fmt.Sprintf("question_%d", index+1)
	}
	return key[:min(len(key), longestKey)]
}

func trimmed(written *string) *string {
	if written == nil {
		return nil
	}
	if text := strings.TrimSpace(*written); text != "" {
		return &text
	}
	return nil
}

func (c *checking) questions(written []questionRequest, options []contactField) []question {
	accepted := []question{}
	if len(written) > mostQuestions {
		c.Check("questions", fmt.Sprintf("at most %d questions", mostQuestions))
		return accepted
	}
	var keys, mapped []string
	for index := range written {
		if known := c.question(index, &written[index], options, &keys, &mapped); known != nil {
			accepted = append(accepted, *known)
		}
	}
	return accepted
}

func (c *checking) question(index int, written *questionRequest, options []contactField, keys, mapped *[]string) *question {
	at := func(name string) string { return fmt.Sprintf("questions.%d.%s", index, name) }
	label, valid := c.text(at("label"), written.Label, longestLabel)
	if !valid {
		return nil
	}
	accepted := &question{Label: label, Kind: shortText, Required: written.Required, ContactField: trimmed(written.ContactField)}
	if name := trimmed(written.Key); name != nil {
		accepted.Key = *name
	} else {
		accepted.Key = questionKey(label, index)
	}
	if !keyShape.MatchString(accepted.Key) || slices.Contains(reservedKeys, accepted.Key) {
		c.Check(at("key"), "must use lowercase letters, digits or underscores and cannot be name, email or website")
		return nil
	}
	if slices.Contains(*keys, accepted.Key) {
		c.Check(at("key"), "keys must be unique")
		return nil
	}
	*keys = append(*keys, accepted.Key)
	if written.Kind != nil {
		accepted.Kind = *written.Kind
	}
	if target := accepted.ContactField; target != nil {
		if !slices.ContainsFunc(options, func(option contactField) bool { return option.Key == *target }) {
			c.Check(at("contact_field"), "is not a contact field that can receive answers")
			return nil
		}
		if slices.Contains(*mapped, *target) {
			c.Check(at("contact_field"), "each contact field can receive only one answer")
			return nil
		}
		*mapped = append(*mapped, *target)
	}
	return accepted
}

func parseInstant(written string) (time.Time, bool) {
	moment, err := time.Parse(time.RFC3339, strings.TrimSpace(written))
	return moment.UTC(), err == nil
}

func cut(text string, longest int) string {
	if utf8.RuneCountInString(text) <= longest {
		return text
	}
	return string([]rune(text)[:longest])
}

func splitName(written string) (first string, last *string) {
	written = strings.TrimSpace(written)
	at := strings.IndexFunc(written, unicode.IsSpace)
	if at < 0 {
		return written, nil
	}
	return written[:at], trimmed(new(written[at:]))
}

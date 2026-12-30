package automations

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"aphel/clock"
	"aphel/text"
)

const (
	longestBase  = 48
	mostKeyTries = 50
)

var (
	validKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	accents  = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c")
	unkeyed = regexp.MustCompile(`[^a-z0-9]+`)
)

func keyFrom(name string) string {
	key := unkeyed.ReplaceAllString(accents.Replace(strings.ToLower(name)), "_")
	key = text.Cut(strings.Trim(key, "_"), longestBase)
	if key == "" || key[0] < 'a' || key[0] > 'z' {
		return strings.TrimRight("automation_"+key, "_")
	}
	return key
}

func unusedKey(ctx context.Context, base string) (string, error) {
	for attempt := 1; attempt <= mostKeyTries; attempt++ {
		candidate := base
		if attempt > 1 {
			candidate += "_" + strconv.Itoa(attempt)
		}
		taken, err := keyTaken(ctx, candidate)
		if err != nil || !taken {
			return candidate, err
		}
	}
	return base + "_" + strings.ReplaceAll(clock.NewID(), "-", ""), nil
}

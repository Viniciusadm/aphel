package doctor

import (
	"net/url"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	redacted       = "[redacted]"
	databaseURL    = "DATABASE_URL"
	previousKeys   = "APP_ENCRYPTION_PREVIOUS_KEYS"
	shortestSecret = 3
	strongSecret   = 8
)

var (
	plainSettings = []string{
		"HTTP_HOST", "HTTP_PORT", "RUN_MIGRATIONS", "RUST_LOG", "WORKER_CONCURRENCY", "WORKER_POLL_INTERVAL_MS",
		"WORKER_JOB_TIMEOUT_SECS", "SCHEDULER_INTERVAL_SECS", "WORKER_HEARTBEAT_INTERVAL_SECS", "HEALTH_REQUIRE_WORKER",
		"HEALTH_WORKER_MAX_SILENCE_SECS", "HEALTH_SCHEDULER_MAX_DELAY_SECS", "HEALTH_QUEUE_MAX_DELAY_SECS",
		"UPGRADE_MIN_FREE_DISK_MB", "WEBHOOKS_ALLOW_PRIVATE_NETWORKS",
	}
	secretSettings = []string{"APP_ENCRYPTION_KEY", previousKeys, "METRICS_TOKEN"}
	secretHints    = []string{"PASSWORD", "SECRET", "TOKEN", "KEY", "CREDENTIAL", "PRIVATE"}
	ownPrefixes    = []string{"APP_", "DATABASE_", "METRICS_", "APHEL_", "WEBHOOK", "HEALTH_", "WORKER_"}
)

type setting struct{ name, value string }

type collected struct {
	lines   []setting
	secrets []string
}

func sensitive(name string) bool {
	name = strings.ToUpper(name)
	return slices.ContainsFunc(secretHints, func(hint string) bool { return strings.Contains(name, hint) })
}

func collect(environment map[string]string) *collected {
	found := &collected{}
	for _, name := range append([]string{databaseURL}, plainSettings...) {
		value, shown := strings.TrimSpace(environment[name]), "(default)"
		if value != "" {
			if name == databaseURL || strings.Contains(value, "://") && strings.Contains(value, "@") {
				found.secrets = append(found.secrets, credentials(value)...)
				value = withoutCredentials(value)
			}
			shown = "`" + cell(value) + "`"
		}
		found.lines = append(found.lines, setting{name, shown})
	}
	names := slices.Clone(secretSettings)
	for name, value := range environment {
		if sensitive(name) || name == databaseURL {
			found.secrets = append(found.secrets, strings.TrimSpace(value))
		}
		own := slices.ContainsFunc(ownPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
		if own && sensitive(name) && !slices.Contains(plainSettings, name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		shown := "not configured"
		if strings.TrimSpace(environment[name]) != "" {
			shown = "configured"
		}
		found.lines = append(found.lines, setting{name, shown})
	}
	for key := range strings.SplitSeq(environment[previousKeys], ",") {
		found.secrets = append(found.secrets, strings.TrimSpace(key))
	}
	return found
}

func currentEnvironment() map[string]string {
	found := map[string]string{}
	for _, one := range os.Environ() {
		name, value, _ := strings.Cut(one, "=")
		found[name] = value
	}
	return found
}

func withoutCredentials(address string) string {
	scheme, rest, found := strings.Cut(address, "://")
	if !found {
		if strings.Contains(address, "@") {
			return redacted
		}
		return address
	}
	bare := rest
	if end := strings.IndexAny(rest, "?#"); end >= 0 {
		bare = rest[:end]
	}
	authority, path := bare, ""
	if at := strings.IndexByte(bare, '/'); at >= 0 {
		authority, path = bare[:at], bare[at:]
	}
	host := authority[strings.LastIndexByte(authority, '@')+1:]
	clean := scheme + "://" + host + path
	if host != authority || bare != rest {
		clean += " (credentials and parameters removed)"
	}
	return clean
}

func credentials(address string) []string {
	_, rest, found := strings.Cut(address, "://")
	if !found {
		return nil
	}
	var values []string
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		user, password, _ := strings.Cut(authority[:at], ":")
		for _, part := range []string{user, password} {
			values = append(values, part)
			if decoded, err := url.PathUnescape(part); err == nil {
				values = append(values, decoded)
			}
		}
	}
	_, query, _ := strings.Cut(rest, "?")
	for pair := range strings.SplitSeq(query, "&") {
		_, value, _ := strings.Cut(pair, "=")
		values = append(values, value)
	}
	return values
}

func redact(text string, secrets []string) string {
	secrets = slices.DeleteFunc(slices.Clone(secrets), func(value string) bool { return utf8.RuneCountInString(value) < shortestSecret })
	slices.SortFunc(secrets, func(left, right string) int { return len(right) - len(left) })
	for _, secret := range slices.Compact(secrets) {
		if utf8.RuneCountInString(secret) >= strongSecret {
			text = strings.ReplaceAll(text, secret, redacted)
			continue
		}
		text = redactIsolated(text, secret)
	}
	return text
}

func redactIsolated(text, secret string) string {
	var written strings.Builder
	for {
		at := strings.Index(text, secret)
		if at < 0 {
			written.WriteString(text)
			return written.String()
		}
		end := at + len(secret)
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[end:])
		written.WriteString(text[:at])
		if !partOfWord(before) && !partOfWord(after) && (before == ':' || before == '=' || after == '@') {
			written.WriteString(redacted)
		} else {
			written.WriteString(secret)
		}
		text = text[end:]
	}
}

func partOfWord(letter rune) bool {
	return letter != utf8.RuneError && (unicode.IsLetter(letter) || unicode.IsNumber(letter) || strings.ContainsRune("_-.", letter))
}

func cell(text string) string { return strings.NewReplacer("|", `\|`, "\n", " ").Replace(text) }

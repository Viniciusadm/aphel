package modadmin

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/module"
)

const (
	longestText     = 500
	longestLongText = 20_000
	longestSecret   = 4096
	longestFieldKey = 64
	fieldPrefix     = "settings."
)

type settings = map[string]any

type settingsChange struct {
	values  settings
	secrets map[string]*string
}

type rejection struct{ code, message string }

func (r *rejection) at(key string) fault.Violation {
	return fault.Violation{Field: fieldPrefix + key, Message: r.message, Code: r.code}
}

func Resolved(declared []module.Setting, stored settings) settings {
	resolved := settings{}
	maps.Copy(resolved, stored)
	for _, setting := range declared {
		if _, given := resolved[setting.Key]; !given && !setting.Secret() && setting.Default != nil {
			resolved[setting.Key] = setting.Default
		}
	}
	return resolved
}

func missing(declared []module.Setting, stored settings, secrets []string) []fault.Violation {
	resolved := Resolved(declared, stored)
	var found []fault.Violation
	for _, setting := range declared {
		if !setting.Required {
			continue
		}
		given := resolved[setting.Key] != nil
		if setting.Secret() {
			given = slices.Contains(secrets, setting.Key)
		}
		if !given {
			found = append(found, (&rejection{"setting_required", "is required"}).at(setting.Key))
		}
	}
	return found
}

func parse(declared []module.Setting, current, input settings) (settingsChange, []fault.Violation) {
	change := settingsChange{values: maps.Clone(current), secrets: map[string]*string{}}
	if change.values == nil {
		change.values = settings{}
	}
	var violations []fault.Violation
	for _, key := range slices.Sorted(maps.Keys(input)) {
		index := slices.IndexFunc(declared, func(setting module.Setting) bool { return setting.Key == key })
		if index < 0 {
			violations = append(violations, (&rejection{"setting_unknown", "is not a setting of this module"}).at(key))
			continue
		}
		if refused := change.apply(declared[index], input[key]); refused != nil {
			violations = append(violations, refused.at(key))
		}
	}
	maps.DeleteFunc(change.values, func(key string, _ any) bool {
		return !slices.ContainsFunc(declared, func(setting module.Setting) bool { return setting.Key == key && !setting.Secret() })
	})
	return change, violations
}

func (c *settingsChange) apply(setting module.Setting, value any) *rejection {
	written, isText := value.(string)
	blank := isText && strings.TrimSpace(written) == ""
	switch {
	case setting.Secret() && value == nil:
		c.secrets[setting.Key] = nil
		return nil
	case setting.Secret() && blank:
		return nil
	case value == nil || blank:
		delete(c.values, setting.Key)
		return nil
	}
	normalized, refused := normalize(setting, value)
	if refused != nil {
		return refused
	}
	if setting.Secret() {
		secret := normalized.(string)
		c.secrets[setting.Key] = &secret
		return nil
	}
	c.values[setting.Key] = normalized
	return nil
}

func normalize(setting module.Setting, value any) (any, *rejection) {
	switch setting.Kind {
	case module.LongText:
		return plain(value, longestLongText)
	case module.Secret:
		return plain(value, longestSecret)
	case module.Email, module.URL:
		return address(setting.Kind, value)
	case module.Number:
		return value, bounded(setting, value)
	case module.Boolean:
		if _, ok := value.(bool); !ok {
			return nil, &rejection{"setting_not_boolean", "must be a boolean"}
		}
		return value, nil
	case module.Select:
		selected, ok := value.(string)
		if !ok || !slices.ContainsFunc(setting.Options, func(option module.Option) bool { return option.Value == selected }) {
			return nil, &rejection{"setting_invalid_option", "is not one of the options"}
		}
		return value, nil
	case module.Field:
		key, ok := value.(string)
		if !ok || key == "" || len(key) > longestFieldKey || strings.Trim(key, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
			return nil, &rejection{"setting_invalid_field", "must be a field key"}
		}
		return value, nil
	}
	return plain(value, longestText)
}

func plain(value any, longest int) (any, *rejection) {
	written, ok := value.(string)
	switch {
	case !ok:
		return nil, &rejection{"setting_not_text", "must be a string"}
	case utf8.RuneCountInString(written) > longest:
		return nil, &rejection{"setting_too_long", fmt.Sprintf("must have at most %d characters", longest)}
	}
	return strings.TrimSpace(written), nil
}

func address(kind module.SettingKind, value any) (any, *rejection) {
	normalized, refused := plain(value, longestText)
	if refused != nil {
		return nil, refused
	}
	written := normalized.(string)
	if kind == module.URL {
		if !strings.HasPrefix(written, "https://") && !strings.HasPrefix(written, "http://") {
			return nil, &rejection{"setting_invalid_url", "must be an http(s) URL"}
		}
		return written, nil
	}
	local, domain, _ := strings.Cut(written, "@")
	if local == "" || !strings.Contains(domain, ".") {
		return nil, &rejection{"setting_invalid_email", "must be a valid email address"}
	}
	return written, nil
}

func bounded(setting module.Setting, value any) *rejection {
	number, ok := decimal(value)
	if !ok {
		return &rejection{"setting_not_number", "must be a number"}
	}
	if setting.Min != nil && number < float64(*setting.Min) || setting.Max != nil && number > float64(*setting.Max) {
		return &rejection{"setting_out_of_range", "must be between " + limit(setting.Min, "-∞") + " and " + limit(setting.Max, "∞")}
	}
	return nil
}

func decimal(value any) (float64, bool) {
	switch number := value.(type) {
	case int64:
		return float64(number), true
	case uint64:
		return float64(number), true
	case float64:
		return number, true
	}
	return 0, false
}

func limit(bound *int64, unlimited string) string {
	if bound == nil {
		return unlimited
	}
	return strconv.FormatInt(*bound, 10)
}

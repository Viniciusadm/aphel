package module

import (
	"context"
	"strings"

	"aphel/database"
	"aphel/secrets"
	"aphel/tenant"
)

const secretOwner = "module"

type Settings map[string]any

func (s Settings) Text(key string) string {
	text, _ := s[key].(string)
	return strings.TrimSpace(text)
}

func (s Settings) Flag(key string) bool {
	flag, _ := s[key].(bool)
	return flag
}

func (s Settings) Number(key string, otherwise int64) int64 {
	if number, ok := s[key].(float64); ok {
		return int64(number)
	}
	return otherwise
}

func SettingsOf(ctx context.Context, key string) (Settings, error) {
	app, err := From(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := database.First(ctx, db, func(row database.Row) (*database.Stored[Settings], error) {
		var kept database.Stored[Settings]
		return &kept, row.Scan(&kept)
	}, "SELECT settings FROM installed_modules WHERE module_key = ?", key)
	if err != nil {
		return nil, err
	}
	resolved := Settings{}
	if stored != nil && *stored != nil && (*stored).Value != nil {
		resolved = (*stored).Value
	}
	for _, declared := range app.modules {
		if declared.Key != key {
			continue
		}
		for _, setting := range declared.Settings {
			if _, given := resolved[setting.Key]; !given && !setting.Secret() && setting.Default != nil {
				resolved[setting.Key] = setting.Default
			}
		}
	}
	return resolved, nil
}

func SecretKey(key, name string) secrets.Key {
	return secrets.Key{OwnerType: secretOwner, OwnerID: key, Name: name}
}

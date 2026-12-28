package config_packages

import (
	"context"
	"embed"
	"slices"
	"strings"

	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/tenant"
)

const (
	templatesFolder = "templates"
	defaultLocale   = "pt-BR"
	templateLetters = "abcdefghijklmnopqrstuvwxyz0123456789_-"
)

//go:embed templates
var templateFiles embed.FS

type templateView struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Author      *string  `json:"author"`
	Locale      string   `json:"locale"`
	Sections    []string `json:"sections"`
}

func readTemplate(key, locale string) (any, bool) {
	if key == "" || strings.Trim(key, templateLetters) != "" {
		return nil, false
	}
	candidates := configuration.Locales
	if slices.Contains(candidates, locale) {
		candidates = append([]string{locale}, candidates...)
	}
	for _, candidate := range candidates {
		content, err := templateFiles.ReadFile(templatesFolder + "/" + key + "/" + candidate + ".json")
		if err != nil {
			continue
		}
		var value any
		if payload.Decode(content, &value) == nil {
			return value, true
		}
	}
	return nil, false
}

func organizationLocale(ctx context.Context) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	locale, err := database.First(ctx, db, database.Value[string], "SELECT locale FROM organization_settings WHERE id = 1")
	if err != nil || locale == nil {
		return defaultLocale, err
	}
	return *locale, nil
}

func listTemplates(ctx context.Context) ([]templateView, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	locale, err := organizationLocale(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := templateFiles.ReadDir(templatesFolder)
	if err != nil {
		return nil, err
	}
	views := []templateView{}
	for _, folder := range folders {
		value, _ := readTemplate(folder.Name(), locale)
		whole, issues := configuration.ParseValue(value)
		if len(issues) > 0 {
			continue
		}
		views = append(views, templateView{folder.Name(), whole.Name, whole.Description, whole.Author, whole.Locale, sorted(whole.Sections)})
	}
	return views, nil
}

func findTemplate(ctx context.Context, key string) (any, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	locale, err := organizationLocale(ctx)
	if err != nil {
		return nil, err
	}
	value, found := readTemplate(key, locale)
	if !found {
		return nil, fault.New(fault.NotFound, "template_not_found", "template was not found")
	}
	return value, nil
}

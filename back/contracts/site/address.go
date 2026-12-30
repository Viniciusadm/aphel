package site

import (
	"context"
	"strings"

	"aphel/module"
	"aphel/organization"
)

func PublicToolsURL(ctx context.Context) (string, error) {
	config, err := organization.Configuration(ctx)
	if err != nil {
		return "", err
	}
	app, err := module.From(ctx)
	if err != nil {
		return "", err
	}
	state, err := app.State(ctx)
	if err != nil {
		return "", err
	}
	base := config.AppBaseURL()
	if state.Enabled(Key) {
		base = config.SiteBaseURL()
	}
	return strings.TrimRight(base, "/"), nil
}

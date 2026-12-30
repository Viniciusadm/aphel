package ai

import (
	"context"

	"aphel/change"
	"aphel/contracts/ai"
	"aphel/modules/ai/gateway"
	"aphel/organization"
)

type session struct {
	task     string
	settings *gateway.Settings
	profile  *organization.Profile
}

func openSession(ctx context.Context, task string) (*session, error) {
	settings, err := gateway.SettingsOf(ctx)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	return &session{task, settings, profile}, err
}

func (s *session) today() string { return gateway.DayIn(s.profile) }

func (s *session) language() string { return gateway.LanguageOf(s.profile.Locale) }

func (s *session) product() string { return s.profile.ProductName() }

func (s *session) complete(ctx context.Context, record *change.Ref, request ai.Request) (*ai.Outcome, error) {
	return models.Complete(ctx, ai.Options{Task: s.task, Record: record}, request)
}

package gateway

import (
	"context"
	"math"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/limit"
	"aphel/module"
	"aphel/organization"
)

const (
	SettingDaily    = "daily_limit"
	SettingHourly   = "user_hourly_limit"
	SettingPersonal = "send_personal_data"
	SettingKept     = "keep_prompts_days"

	UsualDaily  = 200
	UsualHourly = 60
	LongestKept = 90

	nobody = "00000000-0000-0000-0000-000000000000"
)

type Settings struct {
	Daily    int
	Hourly   int
	Personal bool
	Kept     int
}

func numberIn(settings module.Settings, key string, otherwise, least int) int {
	number, written := settings[key].(float64)
	if !written || number < float64(least) {
		return otherwise
	}
	return int(min(number, math.MaxUint32))
}

func SettingsOf(ctx context.Context) (*Settings, error) {
	stored, err := module.SettingsOf(ctx, ai.Key)
	if err != nil {
		return nil, err
	}
	personal, written := stored[SettingPersonal].(bool)
	return &Settings{
		Daily:    numberIn(stored, SettingDaily, UsualDaily, 1),
		Hourly:   numberIn(stored, SettingHourly, UsualHourly, 1),
		Personal: personal || !written,
		Kept:     min(numberIn(stored, SettingKept, 0, 0), LongestKept),
	}, nil
}

func Validate(settings map[string]any) []fault.Violation {
	days, written := settings[SettingKept].(float64)
	if written && (days < 0 || days > LongestKept) {
		return []fault.Violation{{Field: SettingKept, Message: "must be between 0 and 90"}}
	}
	return nil
}

func Today(ctx context.Context) (string, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return "", err
	}
	return DayIn(profile), nil
}

func DayIn(profile *organization.Profile) string {
	zone, _ := clock.Zone(profile.Timezone)
	return clock.Now().In(zone).Format(time.DateOnly)
}

func actorOf(scope *access.Scope) string {
	if id, valid := clock.ParseID(scope.UserID); valid && !scope.IsSystem() {
		return id
	}
	return nobody
}

func reserve(ctx context.Context, settings *Settings) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	if !scope.IsSystem() {
		hourly := limit.Limiter{Scope: ai.Key, Limit: settings.Hourly, Window: time.Hour}
		decision, err := hourly.Hit(ctx, "user:"+actorOf(scope))
		if err != nil {
			return err
		}
		if !decision.Allowed {
			return fault.New(fault.RateLimited, "ai_user_limit_reached", "you reached your hourly limit of AI requests, try again later")
		}
	}
	today, err := Today(ctx)
	if err != nil {
		return err
	}
	allowed, err := countCall(ctx, today, settings.Daily)
	if err == nil && !allowed {
		err = fault.New(fault.RateLimited, "ai_limit_reached", "the organization reached its daily limit of AI requests")
	}
	return err
}

func LanguageOf(locale string) string {
	switch locale = strings.ToLower(locale); {
	case strings.HasPrefix(locale, "pt"):
		return "Brazilian Portuguese (pt-BR)"
	case strings.HasPrefix(locale, "es"):
		return "Spanish"
	}
	return "English"
}

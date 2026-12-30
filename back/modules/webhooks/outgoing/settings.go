package outgoing

import (
	"context"
	"fmt"
	"time"

	"aphel/fault"
	"aphel/organization"
	"aphel/outbound"
	"aphel/payload"
)

const settingsKey = "webhooks"

type delivering struct {
	RequireHTTPS         bool   `json:"require_https,default"`
	TimeoutSecs          uint64 `json:"timeout_secs,default"`
	DisableAfterFailures uint32 `json:"disable_after_failures,default"`
	RetentionDays        uint32 `json:"retention_days,default"`
}

func (d *delivering) Defaults() {
	*d = delivering{TimeoutSecs: 10, DisableAfterFailures: 15, RetentionDays: 30}
}

type Configuration struct{}

func (Configuration) Default() (key string, value any) {
	usual := delivering{}
	usual.Defaults()
	return settingsKey, usual
}

func (Configuration) Check(values map[string]any) []organization.Violation {
	written, given := values[settingsKey]
	if !given {
		return nil
	}
	var wanted delivering
	var problems fault.Problems
	if payload.Convert(written, &wanted) != nil {
		problems.Check(settingsKey, "invalid webhook delivery configuration")
		return problems
	}
	for _, limit := range []struct {
		key              string
		value, min, most uint64
	}{
		{"timeout_secs", wanted.TimeoutSecs, 1, 120},
		{"disable_after_failures", uint64(wanted.DisableAfterFailures), 1, 1000},
		{"retention_days", uint64(wanted.RetentionDays), 1, 3650},
	} {
		if limit.value < limit.min || limit.value > limit.most {
			problems.Check(settingsKey+"."+limit.key, fmt.Sprintf("must be between %d and %d", limit.min, limit.most))
		}
	}
	return problems
}

func deliveringIn(settings *organization.Config) delivering {
	var chosen delivering
	written, given := settings.Extensions[settingsKey]
	if !given || payload.Convert(written, &chosen) != nil {
		chosen.Defaults()
	}
	return chosen
}

func (Configuration) Outbound(settings *organization.Config, base outbound.Policy) outbound.Policy {
	chosen := deliveringIn(settings)
	base.RequireHTTPS, base.Timeout = chosen.RequireHTTPS, time.Duration(chosen.TimeoutSecs)*time.Second
	return base
}

func currentSettings(ctx context.Context) (delivering, error) {
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return delivering{}, err
	}
	return deliveringIn(settings), nil
}

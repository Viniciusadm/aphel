package workflow

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/organization"
	"aphel/outbox"
)

var stagedTypeEvents = []string{"custom_object.created", "custom_object.updated"}

var defaults = outbox.Consumer{
	Name:    "workflow.default_pipelines",
	Accepts: func(event string) bool { return slices.Contains(stagedTypeEvents, event) },
	Consume: func(ctx context.Context, event change.Event) error {
		var payload struct {
			RecordType *string `json:"record_type"`
		}
		if json.Unmarshal(event.Payload, &payload) != nil || payload.RecordType == nil {
			return nil
		}
		return ensurePipeline(access.With(ctx, access.System()), *payload.RecordType)
	},
}

func ensurePipeline(ctx context.Context, recordType string) error {
	if _, err := mappingOf(ctx, recordType); err != nil {
		return nil
	}
	known, err := pipelinesOf(ctx, recordType)
	if err != nil || len(known) > 0 {
		return err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return err
	}
	name := "Funil padrão"
	if strings.HasPrefix(profile.Locale, "en") {
		name = "Default pipeline"
	}
	_, err = createPipeline(ctx, CreatePipelineRequest{RecordType: recordType, Name: name})
	return err
}

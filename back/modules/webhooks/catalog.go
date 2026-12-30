package webhooks

import (
	"context"
	"net/http"
	"strings"

	"aphel/change"
	"aphel/httpapi"
	"aphel/module"
)

type publicEvent struct {
	Type        string  `json:"type"`
	Resource    string  `json:"resource"`
	Description string  `json:"description"`
	Schema      *string `json:"data_schema"`
	Previous    bool    `json:"has_previous"`
	OnlyID      bool    `json:"data_is_id_only"`
}

func catalogRoute(r *httpapi.Group) {
	r.Get("/events/catalog", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(publicEvents(r.Context()))
	})
}

func shown(declared *change.PublicEvent) publicEvent {
	event := publicEvent{Type: declared.Type, Resource: declared.Resource.Key, Description: declared.Description, Previous: declared.Previous != nil, OnlyID: declared.Deleted}
	if !declared.Resource.Payload {
		schema := "#/components/schemas/" + declared.Resource.Schema
		event.Schema = &schema
	}
	return event
}

func publicEvents(ctx context.Context) ([]publicEvent, error) {
	declared, err := module.PublicEvents(ctx)
	if err != nil {
		return nil, err
	}
	events := make([]publicEvent, 0, len(declared))
	for index := range declared {
		events = append(events, shown(&declared[index]))
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	for _, entity := range registry.All() {
		if entity.Custom == nil {
			continue
		}
		for index := range change.CustomEvents {
			event := shown(&change.CustomEvents[index])
			event.Type = strings.Replace(event.Type, "custom.<key>", entity.Type, 1)
			event.Resource, event.Description = entity.Type, event.Description+" ("+entity.Custom.Plural+")"
			events = append(events, event)
		}
	}
	return events, nil
}

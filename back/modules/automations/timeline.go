package automations

import (
	"context"

	"aphel/access"
	"aphel/contracts/timeline"
)

func performedBy(entry *timeline.Entry) (metadata *timeline.EventMetadata, automationID string) {
	metadata, _ = entry.Metadata.(*timeline.EventMetadata)
	if metadata == nil || metadata.Actor.Kind != access.AutomationService || metadata.Actor.ID == nil {
		return nil, ""
	}
	return metadata, *metadata.Actor.ID
}

func nameActors(ctx context.Context, entries []timeline.Entry) error {
	var ids []string
	for index := range entries {
		if _, id := performedBy(&entries[index]); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	names, err := namesOf(ctx, ids)
	if err != nil {
		return err
	}
	for index := range entries {
		metadata, id := performedBy(&entries[index])
		if name, known := names[id]; known && metadata != nil {
			metadata.Automation = &timeline.Automation{ID: id, Name: name}
		}
	}
	return nil
}

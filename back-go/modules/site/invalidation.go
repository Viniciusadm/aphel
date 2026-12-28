package site

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"aphel/change"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/modules/site/blocks"
	"aphel/outbox"
	"aphel/record"
)

var (
	recordActions  = []string{"created", "updated", "deleted", "restored", "purged", "archived", "unarchived"}
	siteWideEvents = []string{"organization.updated", "organization.settings_updated", "module.enabled", "module.disabled"}
	fileEvents     = []string{"attachment.added", "attachment.removed"}
)

func actionOf(event string) string { return event[strings.LastIndexByte(event, '.')+1:] }

var invalidator = outbox.Consumer{
	Name: "site.invalidate",
	Accepts: func(event string) bool {
		return slices.Contains(siteWideEvents, event) || slices.Contains(fileEvents, event) ||
			strings.Contains(event, ".") && slices.Contains(recordActions, actionOf(event))
	},
	Consume: consumeChange,
}

func exposes(bundles []site.Bundle, kind string) bool {
	return slices.ContainsFunc(bundles, func(bundle site.Bundle) bool { return bundle.Exposure(kind) != nil })
}

func consumeChange(ctx context.Context, event change.Event) error {
	if slices.Contains(siteWideEvents, event.Type) {
		return invalidate(ctx, everyTag)
	}
	if event.Record == nil {
		return nil
	}
	if event.Type == personPurged {
		return forgetPerson(ctx, event.Record.ID)
	}
	kind := event.Record.Type
	if slices.Contains(termEntities, kind) {
		return invalidate(ctx, entityTag(kind))
	}
	bundles, err := bundled(ctx)
	if err != nil || !exposes(bundles, kind) {
		return err
	}
	if actionOf(event.Type) == "updated" {
		if err := followMoves(ctx, bundles, kind, event.Payload); err != nil {
			return err
		}
	}
	return invalidate(ctx, recordTag(kind, event.Record.ID), entityTag(kind))
}

func addressFields(bundles []site.Bundle, kind string) (fields []string) {
	var prefixed []string
	for _, bundle := range bundles {
		for _, page := range bundle.Pages {
			if page.Source.Kind == site.Record && page.Source.Entity == kind {
				fields = append(fields, page.Source.MatchField)
			}
			if page.Prefix != nil && page.Prefix.Entity == kind {
				prefixed = append(prefixed, page.Prefix.Field)
			}
		}
	}
	return append(fields, prefixed...)
}

func changedText(value any) (string, bool) {
	switch value := value.(type) {
	case string:
		return value, true
	case json.Number:
		return value.String(), true
	}
	return "", false
}

func followMoves(ctx context.Context, bundles []site.Bundle, kind string, written json.RawMessage) error {
	content, err := blocks.Decode(string(written))
	if err != nil {
		return nil
	}
	changes := listAt(content, "changes")
	for _, field := range addressFields(bundles, kind) {
		index := slices.IndexFunc(changes, func(changed any) bool { return textAt(changed, "field") == field })
		if index < 0 {
			continue
		}
		old, hadOld := changedText(at(changes[index], "old"))
		to, hasNew := changedText(at(changes[index], "new"))
		if !hadOld || !hasNew {
			continue
		}
		if err := recordMove(ctx, kind, field, old, to); err != nil {
			return err
		}
	}
	return nil
}

func invalidateWithin(ctx context.Context, tx *database.Tx, changed change.Ref) error {
	if changed.Type == site.AppearanceEntity || changed.Type == site.DesignEntity {
		return queueInvalidation(ctx, tx, everyTag)
	}
	bundles, err := bundled(ctx)
	if err != nil {
		slog.WarnContext(ctx, "site exposures unavailable; invalidating the whole site cache", "error", err)
		return queueInvalidation(ctx, tx, everyTag)
	}
	if !exposes(bundles, changed.Type) {
		return nil
	}
	return queueInvalidation(ctx, tx, recordTag(changed.Type, changed.ID), entityTag(changed.Type))
}

func removalInvalidates(ctx context.Context, tx *database.Tx, _ *record.Entity, removed change.Ref) error {
	return invalidateWithin(ctx, tx, removed)
}

var invalidating = &record.Hooks{
	Priority: 90,
	Saved: func(ctx context.Context, tx *database.Tx, write *record.Write) error {
		return invalidateWithin(ctx, tx, write.Record)
	},
	Deleted: removalInvalidates, Archiving: removalInvalidates, Restored: removalInvalidates,
}

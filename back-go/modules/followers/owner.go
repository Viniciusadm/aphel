package followers

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"aphel/change"
	"aphel/module"
	"aphel/record"
)

const customPrefix = "custom."

var ownerActions = []string{"created", "updated", "owner_changed"}

func splitEvent(kind string) (prefix, action string) {
	at := strings.LastIndexByte(kind, '.')
	if at < 0 {
		return "", kind
	}
	return kind[:at], kind[at+1:]
}

func prefixOf(entity *record.Entity) string {
	prefix, _ := splitEvent(entity.Events("updated"))
	return prefix
}

func concernsOwner(ctx context.Context, kind string) bool {
	prefix, action := splitEvent(kind)
	if !slices.Contains(ownerActions, action) {
		return false
	}
	if strings.HasPrefix(prefix, customPrefix) {
		return true
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "could not read the record types", "error", err)
		return false
	}
	return slices.ContainsFunc(registry.All(), func(entity *record.Entity) bool { return prefixOf(entity) == prefix })
}

func followAsOwner(ctx context.Context, event change.Event) error {
	if event.Record == nil {
		return nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	entity := registry.Find(event.Record.Type)
	prefix, action := splitEvent(event.Type)
	if entity == nil || prefixOf(entity) != prefix || entity.OwnerColumn == "" {
		return nil
	}
	changesOwner := func(known change.Field) bool { return known.Field == entity.OwnerColumn }
	if action == "updated" && !slices.ContainsFunc(changesIn(event.Payload), changesOwner) {
		return nil
	}
	ownerID, err := findOwner(ctx, entity, event.Record.ID)
	if err != nil || ownerID == nil {
		return err
	}
	wants, err := followsOwned(ctx, *ownerID)
	if err != nil || !wants {
		return err
	}
	return addFollower(ctx, *event.Record, *ownerID, asOwner, event.OccurredAt)
}

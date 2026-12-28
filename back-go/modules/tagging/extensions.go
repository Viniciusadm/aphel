package tagging

import (
	"context"

	"aphel/change"
	"aphel/contracts/configuration"
	"aphel/contracts/provisioning"
	"aphel/contracts/search"
	"aphel/contracts/tagging"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	eventTagged   = "record.tagged"
	eventUntagged = "record.untagged"
	eventUpdated  = "tag.updated"
	eventDeleted  = "tag.deleted"
)

var extensions = append([]any{
	&query.ReferenceSet{Key: "tags", Label: "Tags", Links: "taggings", ValueColumn: "tag_id", Labels: "tags"},
	&record.Hooks{
		Priority: module.UsualPriority, Saving: keepKnownTerms, Validating: checkVocabularies,
		Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
			return removeRecordTaggings(ctx, tx, subject)
		},
	},
	&module.Reference{Kind: tagging.TagReference, Exists: func(ctx context.Context, id string) (bool, error) {
		_, err := findTag(ctx, id)
		return module.Exists(err)
	}},
	&provisioning.Provisioner{Kind: tagging.VocabularyProvision, Apply: provisionVocabulary},
	&records.Include{Key: "tags", Supports: isTaggable, Load: includeTags},
	&search.Content{
		Key: "tags", Applies: isTaggable, Load: tagNames, Affected: refreshed,
		Listens: []string{eventTagged, eventUntagged, eventUpdated, eventDeleted},
	},
	publicTerms{},
	mergedTaggings{},
	section{},
	&configuration.References{Kind: tagging.TagReference, PackageKeys: packageKeys, Keys: referenceKeys},
	&configuration.FragmentLayout{Section: sectionKey, Collections: []configuration.FragmentCollection{{Kind: sectionTagKind, Fields: []string{"key"}}}},
}, operations...)

func isTaggable(ctx context.Context, kind string) (bool, error) {
	_, err := checkTaggable(ctx, kind)
	if fault.Is(err, CodeNotTaggable) {
		return false, nil
	}
	return err == nil, err
}

func includeTags(ctx context.Context, kind string, ids []string) (map[string]any, error) {
	entity, err := taggableEntity(ctx, kind)
	if err != nil {
		return nil, err
	}
	visible, err := query.Allowed(ctx, entity, entity.Read, ids)
	if err != nil {
		return nil, err
	}
	grouped, err := tagsByRecord(ctx, entity.Type, visible)
	if err != nil {
		return nil, err
	}
	included := make(map[string]any, len(ids))
	for _, id := range ids {
		included[id] = append([]tagging.TagSummary{}, grouped[id]...)
	}
	return included, nil
}

func tagNames(ctx context.Context, kind string, ids []string) (map[string]string, error) {
	found, err := summariesOf(ctx, kind, ids)
	names := map[string]string{}
	for _, entry := range found {
		if known := names[entry.recordID]; known != "" {
			names[entry.recordID] = known + " " + entry.tag.Name
		} else {
			names[entry.recordID] = entry.tag.Name
		}
	}
	return names, err
}

func refreshed(ctx context.Context, event change.Event) ([]search.Refresh, error) {
	switch {
	case event.Record == nil:
		return nil, nil
	case event.Type == eventDeleted:
		return []search.Refresh{search.Everything()}, nil
	case event.Type == eventUpdated:
		tagged, err := recordsTagged(ctx, event.Record.ID)
		if err != nil {
			return nil, err
		}
		var refreshes []search.Refresh
		for _, found := range tagged {
			if last := len(refreshes) - 1; last >= 0 && refreshes[last].Type == found.Type {
				refreshes[last].IDs = append(refreshes[last].IDs, found.ID)
			} else {
				refreshes = append(refreshes, search.Refresh{Type: found.Type, IDs: []string{found.ID}})
			}
		}
		return refreshes, nil
	}
	return []search.Refresh{{Type: event.Record.Type, IDs: []string{event.Record.ID}}}, nil
}

type mergedTaggings struct{}

func (mergedTaggings) Move(ctx context.Context, tx *database.Tx, recordType, from, to string) (map[string]int64, error) {
	moved, err := moveTaggings(ctx, tx, change.Ref{Type: recordType, ID: from}, to)
	return map[string]int64{"tags": moved}, err
}

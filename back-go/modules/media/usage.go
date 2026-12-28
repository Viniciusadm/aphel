package media

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/record"
	"aphel/records"
)

const codeInUse = "media_asset_in_use"

type Usage struct {
	RecordType string  `json:"record_type"`
	RecordID   string  `json:"record_id"`
	TypeLabel  string  `json:"type_label"`
	Label      *string `json:"label"`
}

func attached(ctx context.Context, values record.Values) ([]change.Ref, error) {
	file, _ := values["file"].(string)
	if file == "" {
		return nil, nil
	}
	found, err := files.AttachedRecords(ctx, file)
	return slices.DeleteFunc(found, func(subject change.Ref) bool { return subject.Type == asset }), err
}

func keepUsed(ctx context.Context, _ *database.Tx, entity *record.Entity, subject change.Ref) error {
	ctx = access.With(ctx, access.System())
	values, err := records.Load(ctx, entity, subject.ID)
	if err != nil || values == nil {
		return err
	}
	used, err := attached(ctx, values)
	if err != nil || len(used) == 0 {
		return err
	}
	return fault.Newf(fault.Conflict, codeInUse, "the file is used by %d record(s); remove it from them before deleting it from the library", len(used))
}

func usageOf(ctx context.Context, written string) ([]Usage, error) {
	if err := access.Require(ctx, canRead); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var values record.Values
	if id, valid := clock.ParseID(written); valid {
		if values, err = records.Load(ctx, registry.Find(asset), id); err != nil {
			return nil, err
		}
	}
	if values == nil {
		return nil, fault.New(fault.NotFound, "", "asset not found")
	}
	used, err := attached(ctx, values)
	if err != nil {
		return nil, err
	}
	titles, err := titlesOf(ctx, registry, used)
	usage := make([]Usage, len(used))
	for index, subject := range used {
		usage[index] = Usage{subject.Type, subject.ID, subject.Type, titles[subject]}
		if known := registry.Find(subject.Type); known != nil && known.Custom != nil {
			usage[index].TypeLabel = known.Custom.Plural
		}
	}
	return usage, err
}

func titlesOf(ctx context.Context, registry *record.Registry, used []change.Ref) (map[change.Ref]*string, error) {
	byType := map[string][]string{}
	for _, subject := range used {
		if registry.Find(subject.Type) != nil {
			byType[subject.Type] = append(byType[subject.Type], subject.ID)
		}
	}
	titles := map[change.Ref]*string{}
	for kind, ids := range byType {
		labels, err := records.Labels(ctx, kind, ids)
		if err != nil {
			return nil, err
		}
		for id, label := range labels {
			titles[change.Ref{Type: kind, ID: id}] = label.Title
		}
	}
	return titles, nil
}

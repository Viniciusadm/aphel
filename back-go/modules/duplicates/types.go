package duplicates

import (
	"context"

	"aphel/access"
	"aphel/fields"
)

type permissions struct {
	Read   access.Permission `json:"read"`
	Update access.Permission `json:"update"`
	Delete access.Permission `json:"delete"`
}

type described struct {
	RecordType  string      `json:"record_type"`
	Label       *string     `json:"label"`
	Custom      bool        `json:"custom"`
	Rules       []setting   `json:"rules"`
	MergeFields []string    `json:"merge_fields"`
	Permissions permissions `json:"permissions"`
}

func types(ctx context.Context) ([]described, error) {
	known, err := kinds(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found := []described{}
	for _, one := range known {
		if !scope.Has(one.Read) {
			continue
		}
		settings, err := one.settings(ctx)
		if err != nil {
			return nil, err
		}
		set, err := fields.Visible(ctx, one.Entity)
		if err != nil {
			return nil, err
		}
		keys, err := one.mergeKeys(ctx)
		if err != nil {
			return nil, err
		}
		item := described{RecordType: one.Type, Custom: dynamic(one.Entity), Rules: settings, MergeFields: []string{}, Permissions: permissions{one.Read, one.Update, one.Delete}}
		if label := one.PluralLabels().Text(); label != "" {
			item.Label = &label
		}
		for _, key := range keys {
			if choosable(set, key) {
				item.MergeFields = append(item.MergeFields, key)
			}
		}
		found = append(found, item)
	}
	return found, nil
}

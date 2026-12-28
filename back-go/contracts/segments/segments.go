package segments

import (
	"context"

	"aphel/module"
)

const (
	Key        = "segments"
	RecordType = "segments.segment"
)

var Contract = module.Contract{Name: "segments", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: RecordType, Kind: module.ReferenceKey, Description: "A saved record filter"},
	{Key: "segments.target_reader", Kind: module.ExtensionPointKey, Description: "Readable saved filter target metadata"},
}}

type TargetReader interface {
	Target(ctx context.Context, id string) (recordType string, found bool, err error)
}

func Target(ctx context.Context, id string) (recordType string, found bool, err error) {
	reader, enabled, err := module.Provider[TargetReader](ctx)
	if err != nil || !enabled {
		return "", false, err
	}
	return reader.Target(ctx, id)
}

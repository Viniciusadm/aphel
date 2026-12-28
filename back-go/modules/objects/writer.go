package objects

import (
	"context"

	contract "aphel/contracts/objects"
	"aphel/objects"
	"aphel/objects/settings"
)

type writer struct{}

func (writer) Create(ctx context.Context, object *contract.Object) error {
	_, err := settings.Create(ctx, settings.CreateRequest{
		Key: object.Key, Singular: object.Singular, Plural: object.Plural, Description: object.Description, Icon: object.Icon, Color: object.Color, Owned: object.OwnerEnabled,
	}, &settings.Managed{Module: object.Module, Declared: declaration(object.Declared), Internal: object.Internal, Reach: object.Reach})
	return err
}

func declaration(written map[string]any) *objects.Declaration {
	if written == nil {
		return nil
	}
	declared := objects.Declaration(written)
	return &declared
}

var _ contract.Writer = writer{}

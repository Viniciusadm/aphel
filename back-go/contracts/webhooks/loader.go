package webhooks

import (
	"context"

	"aphel/module"
)

type Loader struct {
	Resource string
	Load     func(ctx context.Context, id string) (any, error)
}

func LoaderOf(ctx context.Context, resource string) (*Loader, error) {
	loaders, err := module.Extensions[*Loader](ctx)
	if err != nil {
		return nil, err
	}
	for _, loader := range loaders {
		if loader.Resource == resource {
			return loader, nil
		}
	}
	return nil, nil
}

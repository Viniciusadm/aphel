package module

import "context"

func AllExtensions[T any](ctx context.Context) ([]T, error) {
	app, err := From(ctx)
	if err != nil {
		return nil, err
	}
	var found []T
	for _, declared := range app.modules {
		for _, extension := range declared.Extensions {
			if matched, ok := extension.(T); ok {
				found = append(found, matched)
			}
		}
	}
	return found, nil
}

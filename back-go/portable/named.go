package portable

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/contracts/configuration"
	folding "aphel/text"
)

func (i *Issues) Name(written, path string, longest int, seen map[string]bool) {
	name := strings.TrimSpace(written)
	if length := utf8.RuneCountInString(name); length == 0 || length > longest {
		i.Add(path, "invalid_name", fmt.Sprintf("must have between 1 and %d characters", longest))
		return
	}
	if seen[folding.Fold(name)] {
		i.Add(path, "duplicated_name", "is declared more than once")
	}
	seen[folding.Fold(name)] = true
}

func Keyed[T any](ctx context.Context, kind string, items []T, named func(*T) configuration.Named) ([]configuration.Keyed, error) {
	names := make([]configuration.Named, len(items))
	for index := range items {
		names[index] = named(&items[index])
	}
	return configuration.Assigned(ctx, kind, names)
}

func References[T, S any](kind, section string, key func(*T) string, stored func(context.Context) ([]S, []configuration.Keyed, error)) *configuration.References {
	return &configuration.References{
		Kind: kind,
		PackageKeys: func(whole *configuration.Package) []string {
			entries, _ := configuration.ParseSection[[]T](whole.Section(section))
			keys := make([]string, len(entries))
			for index := range entries {
				keys[index] = key(&entries[index])
			}
			return keys
		},
		Keys: func(ctx context.Context) (map[string]string, error) {
			_, keyed, err := stored(ctx)
			keys := make(map[string]string, len(keyed))
			for _, known := range keyed {
				keys[known.ID] = known.Key
			}
			return keys, err
		},
	}
}

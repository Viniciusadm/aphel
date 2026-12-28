package preferences

import (
	"context"
	"regexp"

	"aphel/fault"
	"aphel/module"
)

const (
	coreInterface      = "core"
	interfaceField     = "ui_plugin"
	unavailableProblem = "must be an enabled plugin that provides an interface"
)

type InterfaceDirectory interface {
	HasInterface(ctx context.Context, plugin string) (bool, error)
}

var pluginShape = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func available(ctx context.Context, plugin string) (bool, error) {
	directories, err := module.Extensions[InterfaceDirectory](ctx)
	if err != nil || !pluginShape.MatchString(plugin) {
		return false, err
	}
	for _, directory := range directories {
		if found, err := directory.HasInterface(ctx, plugin); err != nil || found {
			return found, err
		}
	}
	return false, nil
}

func checkInterface(ctx context.Context, plugin string, problems *fault.Problems) error {
	found, err := available(ctx, plugin)
	if err == nil && !found {
		problems.Check(interfaceField, unavailableProblem)
	}
	return err
}

func effective(ctx context.Context, chosen, fallback *string) (*string, error) {
	if chosen != nil && *chosen == coreInterface {
		return nil, nil
	}
	for _, candidate := range []*string{chosen, fallback} {
		if candidate == nil {
			continue
		}
		if found, err := available(ctx, *candidate); err != nil {
			return nil, err
		} else if found {
			return candidate, nil
		}
	}
	return nil, nil
}

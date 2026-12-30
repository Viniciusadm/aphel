package modadmin

import (
	"context"
	"encoding/json"

	"aphel/fault"
	"aphel/module"
)

type PluginPackage struct {
	Content               []byte
	RolePresets           []string
	DryRun                bool
	AcknowledgeConflicts  bool
	AcknowledgeWebVersion *string
}

type PluginToggle struct {
	Enabled               bool
	AcknowledgeConflicts  bool
	AcknowledgeWebVersion *string
}

type InstalledPlugin struct {
	Status    int
	Installed bool
	Key       string
	Version   string
	Body      any
}

type PluginManager interface {
	Plugins(ctx context.Context) (any, error)
	Readiness(ctx context.Context) (any, error)
	BackendErrors(ctx context.Context) ([]string, error)
	InstallPlugin(ctx context.Context, wanted PluginPackage) (*InstalledPlugin, error)
	InstallPack(ctx context.Context, wanted PluginPackage) (*InstalledPlugin, error)
	TogglePlugin(ctx context.Context, key string, wanted PluginToggle) (any, error)
	UninstallPlugin(ctx context.Context, key string, purge bool) error
	ReapplyGrants(ctx context.Context, key string) (any, error)
	PluginSettings(ctx context.Context, key string) (any, error)
	ConfigurePlugin(ctx context.Context, key string, values map[string]json.RawMessage) (any, error)
}

func Plugins(ctx context.Context) (PluginManager, error) {
	known, err := module.Extensions[PluginManager](ctx)
	if err != nil {
		return nil, err
	}
	if len(known) == 0 {
		return nil, fault.New(fault.NotFound, "module_not_installed", "this build has no runtime plugin module")
	}
	return known[0], nil
}

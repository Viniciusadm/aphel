package config_packages

import (
	"context"
	"encoding/json"

	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/installer"
	"aphel/module"
	"aphel/payload"
)

var Module = module.Module{
	Key:       configuration.Key,
	Name:      "Configuration packages",
	Routes:    routes,
	Tables:    []string{"config_package_installs", "config_package_versions", "config_package_version_items"},
	Contracts: []module.Contract{configuration.Contract},
	Extensions: []any{
		itemKeys{}, packages{}, versions{}, catalog{}, fieldFragments, teamReferences, installer.Configurator(configure),
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create config package installs", File: "1000_create_config_package_installs.sql"},
		{Version: 2, Description: "create config package versions", File: "2170_create_config_package_versions.sql"},
	},
}

type (
	packages struct{}
	versions struct{}
	catalog  struct{}
)

var (
	_ configuration.Packages = packages{}
	_ configuration.Versions = versions{}
	_ configuration.Catalog  = catalog{}
	_ configuration.Keys     = itemKeys{}
	_ module.ReferenceKeys   = itemKeys{}
)

func contentOf(written json.RawMessage) (content any, err error) {
	if err := payload.Decode(written, &content); err != nil {
		return nil, fault.New(fault.Validation, configuration.CodeInvalidPackage, "the package is not valid")
	}
	return content, nil
}

func sourceOf(from configuration.Source) (source, error) {
	if from.Template != "" {
		return source{template: &from.Template}, nil
	}
	content, err := contentOf(from.Package)
	return source{content: content}, err
}

func (packages) Export(ctx context.Context, request configuration.ExportRequest, locale string) (*configuration.Package, error) {
	return exportPackage(ctx, request, locale)
}

func (packages) Plan(ctx context.Context, from configuration.Source) (*configuration.Plan, error) {
	resolved, err := sourceOf(from)
	if err != nil {
		return nil, err
	}
	return planPackage(ctx, resolved)
}

func (packages) Apply(ctx context.Context, request configuration.ApplyRequest) (*configuration.Result, error) {
	resolved, err := sourceOf(request.Source)
	if err != nil {
		return nil, err
	}
	return applyPackage(ctx, resolved, request.Fingerprint, request.Decisions)
}

func (versions) Compare(ctx context.Context, written json.RawMessage) (*configuration.Comparison, error) {
	content, err := contentOf(written)
	if err != nil {
		return nil, err
	}
	return compareVersion(ctx, content)
}

func (versions) Apply(ctx context.Context, request configuration.ApplyVersion) (*configuration.VersionResult, error) {
	content, err := contentOf(request.Package)
	if err != nil {
		return nil, err
	}
	return applyVersion(ctx, content, request)
}

func (catalog) InstalledVersions(ctx context.Context) ([][2]string, error) {
	installed, err := listVersions(ctx)
	pairs := make([][2]string, len(installed))
	for index := range installed {
		pairs[index] = [2]string{installed[index].PackageID, installed[index].Version}
	}
	return pairs, err
}

func (catalog) TemplateExists(key, locale string) bool {
	_, found := readTemplate(key, locale)
	return found
}

func (catalog) Installation(ctx context.Context, id string) (*configuration.InstallationReference, error) {
	if err := administer(ctx); err != nil {
		return nil, err
	}
	found, err := findInstall(ctx, id)
	if err != nil || found == nil {
		return nil, err
	}
	return &configuration.InstallationReference{ID: found.ID, TemplateKey: found.TemplateKey}, nil
}

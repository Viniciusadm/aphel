package config_packages

import (
	"encoding/json"
	"net/http"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/fault"
	"aphel/httpapi"
)

type planRequest struct {
	Package  any     `json:"package,default"`
	Template *string `json:"template"`
}

type applyRequest struct {
	Package     any                     `json:"package,default"`
	Template    *string                 `json:"template"`
	Fingerprint string                  `json:"fingerprint"`
	Decisions   configuration.Decisions `json:"decisions,default"`
}

type compareRequest struct {
	Package any `json:"package"`
}

type applyVersionRequest struct {
	Package     any                                 `json:"package"`
	Fingerprint string                              `json:"fingerprint"`
	Resolutions map[string]configuration.Resolution `json:"resolutions,default"`
}

type documentView struct {
	Format        string         `json:"format"`
	FormatVersion uint32         `json:"format_version"`
	MinAphel      string         `json:"min_aphel_version"`
	ID            *string        `json:"id,omitempty"`
	Version       *string        `json:"version,omitempty"`
	Name          string         `json:"name"`
	Description   *string        `json:"description"`
	Author        *string        `json:"author"`
	Locale        string         `json:"locale"`
	Sections      map[string]any `json:"sections"`
}

type installerView struct {
	ID   string  `json:"id"`
	Name *string `json:"name"`
}

type summaryView struct {
	configuration.Summary
	Nothing  bool     `json:"no_op"`
	Sections []string `json:"sections"`
}

type installView struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	FormatVersion int            `json:"format_version"`
	TemplateKey   *string        `json:"template_key"`
	Summary       summaryView    `json:"summary"`
	InstalledBy   *installerView `json:"installed_by"`
	InstalledAt   clock.Moment   `json:"installed_at"`
}

type installDetail struct {
	installView
	Package json.RawMessage `json:"package"`
}

type resultView struct {
	Install installView           `json:"install"`
	Summary configuration.Summary `json:"summary"`
	Applied []configuration.Item  `json:"applied"`
}

type versionView struct {
	ID          string         `json:"id"`
	PackageID   string         `json:"package_id"`
	Version     string         `json:"version"`
	Name        string         `json:"name"`
	InstallID   string         `json:"install_id"`
	Origin      *string        `json:"origin"`
	Hash        string         `json:"package_sha256"`
	InstalledBy *installerView `json:"installed_by"`
	InstalledAt clock.Moment   `json:"installed_at"`
}

type versionItemView struct {
	configuration.VersionItem
	NeedsResolution bool `json:"needs_resolution"`
}

type comparisonView struct {
	Valid       bool                         `json:"valid"`
	Package     *configuration.Identity      `json:"package"`
	Installed   *versionView                 `json:"installed"`
	Relation    *string                      `json:"relation"`
	Issues      []configuration.Issue        `json:"issues"`
	Sections    []string                     `json:"sections"`
	Items       []versionItemView            `json:"items"`
	Summary     configuration.VersionSummary `json:"summary"`
	Fingerprint string                       `json:"fingerprint"`
}

type versionResultView struct {
	Version         *versionView          `json:"version"`
	PreviousVersion *string               `json:"previous_version"`
	KeptLocal       []string              `json:"kept_local"`
	Summary         configuration.Summary `json:"summary"`
}

func installerOf(id, name *string) *installerView {
	if id == nil {
		return nil
	}
	return &installerView{*id, name}
}

func numberIn(summary map[string]any, name string) int {
	switch written := summary[name].(type) {
	case int:
		return written
	case int64:
		return int(written)
	case uint64:
		return int(written)
	case float64:
		return int(written)
	}
	return 0
}

func viewOfSummary(written map[string]any) summaryView {
	nothing, _ := written["no_op"].(bool)
	view := summaryView{Nothing: nothing, Sections: []string{}, Summary: configuration.Summary{
		Create: numberIn(written, "create"), Update: numberIn(written, "update"),
		SkipConflict: numberIn(written, "skip_conflict"), Unchanged: numberIn(written, "unchanged"),
	}}
	switch listed := written["sections"].(type) {
	case []string:
		view.Sections = listed
	case []any:
		for _, item := range listed {
			if key, ok := item.(string); ok {
				view.Sections = append(view.Sections, key)
			}
		}
	}
	return view
}

func viewOfInstall(install *configuration.Install) installView {
	return installView{install.ID, install.Name, install.FormatVersion, install.TemplateKey, viewOfSummary(install.Summary),
		installerOf(install.InstalledBy, install.InstalledByName), clock.Moment{Time: install.InstalledAt}}
}

func viewOfVersion(version *configuration.InstalledVersion) *versionView {
	if version == nil {
		return nil
	}
	return &versionView{version.ID, version.PackageID, version.Version, version.Name, version.InstallID, version.Origin, version.Hash,
		installerOf(version.InstalledBy, version.InstalledByName), clock.Moment{Time: version.InstalledAt}}
}

func viewOfComparison(found *configuration.Comparison) *comparisonView {
	items := make([]versionItemView, len(found.Items))
	for index, item := range found.Items {
		items[index] = versionItemView{item, item.NeedsResolution()}
	}
	return &comparisonView{found.Valid, found.Package, viewOfVersion(found.Installed), found.Relation, found.Issues, found.Sections, items, found.Summary, found.Fingerprint}
}

func chosenSource(content any, template *string) (source, error) {
	if (content == nil) == (template == nil) {
		return source{}, fault.Field("invalid package source", "package", "send either package or template")
	}
	return source{content, template}, nil
}

func answer[T, V any](w http.ResponseWriter, found *T, err error, view func(*T) V) error {
	if err != nil {
		return err
	}
	return httpapi.Answer(w, http.StatusOK, view(found))
}

func routes(r *httpapi.Group) {
	r.Get("/config-packages/sections", func(w http.ResponseWriter, r *http.Request) error {
		if err := administer(r.Context()); err != nil {
			return err
		}
		known, err := newEngine(r.Context())
		return answer(w, known, err, func(known *engine) any { return map[string]any{"sections": known.keys()} })
	})
	r.Post("/config-packages/export", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[configuration.ExportRequest](w, r)
		if err != nil {
			return err
		}
		whole, err := exportPackage(r.Context(), request, defaultLocale)
		return answer(w, whole, err, func(p *configuration.Package) documentView {
			return documentView{p.Format, p.FormatVersion, p.MinAphel, p.ID, p.Version, p.Name, p.Description, p.Author, p.Locale, p.Sections}
		})
	})
	r.Get("/config-packages/templates", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listTemplates(r.Context()))
	})
	r.Get("/config-packages/templates/{key}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(findTemplate(r.Context(), r.PathValue("key")))
	})
	r.Post("/config-packages/plan", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[planRequest](w, r)
		if err != nil {
			return err
		}
		from, err := chosenSource(request.Package, request.Template)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(planPackage(r.Context(), from))
	})
	r.Post("/config-packages/apply", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[applyRequest](w, r)
		if err != nil {
			return err
		}
		from, err := chosenSource(request.Package, request.Template)
		if err != nil {
			return err
		}
		result, err := applyPackage(r.Context(), from, request.Fingerprint, request.Decisions)
		return answer(w, result, err, func(made *configuration.Result) resultView {
			return resultView{viewOfInstall(made.Install), made.Summary, append([]configuration.Item{}, made.Applied...)}
		})
	})
	installRoutes(r)
	versionRoutes(r)
}

func installRoutes(r *httpapi.Group) {
	r.Get("/config-packages/installs", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := listInstalls(r.Context(), page)
		if err != nil {
			return err
		}
		views := make([]installView, len(found))
		for index := range found {
			views[index] = viewOfInstall(&found[index])
		}
		return httpapi.AnswerPage(w, page, total, views)
	})
	r.Get("/config-packages/installs/{id}", func(w http.ResponseWriter, r *http.Request) error {
		found, err := requireInstall(r.Context(), r.PathValue("id"))
		return answer(w, found, err, func(install *configuration.Install) installDetail {
			return installDetail{viewOfInstall(install), install.Package}
		})
	})
}

func versionRoutes(r *httpapi.Group) {
	r.Get("/config-package-versions", func(w http.ResponseWriter, r *http.Request) error {
		found, err := listVersions(r.Context())
		if err != nil {
			return err
		}
		views := make([]*versionView, len(found))
		for index := range found {
			views[index] = viewOfVersion(&found[index])
		}
		return httpapi.Answer(w, http.StatusOK, views)
	})
	r.Post("/config-package-versions/compare", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[compareRequest](w, r)
		if err != nil {
			return err
		}
		found, err := compareVersion(r.Context(), request.Package)
		return answer(w, found, err, viewOfComparison)
	})
	r.Post("/config-package-versions/apply", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[applyVersionRequest](w, r)
		if err != nil {
			return err
		}
		result, err := applyVersion(r.Context(), request.Package, configuration.ApplyVersion{Resolutions: request.Resolutions, Fingerprint: request.Fingerprint})
		return answer(w, result, err, func(made *configuration.VersionResult) versionResultView {
			return versionResultView{viewOfVersion(made.Version), made.PreviousVersion, made.KeptLocal, made.Summary}
		})
	})
}

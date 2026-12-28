package pack

import (
	"fmt"
	"slices"
	"strings"

	"aphel/contracts/provisioning"
	"aphel/fault"
	"aphel/modules/wasm_runtime/bundle"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/payload"
)

const (
	File         = "pack.toml"
	LargestBytes = 200 << 20

	CodeInvalid        = "plugin_pack_invalid"
	codeSettingInvalid = "plugin_pack_setting_invalid"

	mostEntries    = 64
	mostPlugins    = 32
	mostResources  = 64
	mostFolders    = 16
	longestKey     = 48
	longestName    = 120
	fallbackLocale = "en"
)

var archive = &bundle.Archive{Name: "pack", Largest: LargestBytes, Size: "200 MB", Files: mostEntries, Refuse: Invalid}

func Invalid(message string) error { return fault.New(fault.Validation, CodeInvalid, message) }

type Manifest struct {
	_             payload.Strict
	Key           string     `json:"key"`
	Name          string     `json:"name"`
	Version       string     `json:"version"`
	Description   *string    `json:"description"`
	RolePresets   []string   `json:"role_presets,default"`
	Plugins       []Entry    `json:"plugins,default"`
	RequiresAphel *string    `json:"requires_aphel"`
	Modules       []string   `json:"requires_modules,default"`
	Configuration []string   `json:"configuration,default"`
	Resources     []Resource `json:"provision,default"`
}

type Entry struct {
	_        payload.Strict
	File     string         `json:"file"`
	Settings map[string]any `json:"settings,default"`
}

type Resource struct {
	_         payload.Strict
	Key       string                `json:"key"`
	Kind      string                `json:"kind"`
	Target    *string               `json:"target"`
	Mode      provisioning.Mode     `json:"mode,default"`
	Data      any                   `json:"data,default"`
	DependsOn []string              `json:"depends_on,default"`
	Unique    *string               `json:"unique"`
	Conflict  provisioning.Conflict `json:"path_conflict,default"`
}

func (r *Resource) Defaults() { r.Mode, r.Conflict = provisioning.Seed, provisioning.Fail }

type Member struct {
	Package  *bundle.Package
	Settings map[string]any
}

func (m *Member) Manifest() *manifest.Manifest { return m.Package.Manifest }

type Pack struct {
	Manifest      *Manifest
	Members       []Member
	Configuration []Configuration
}

func (p *Pack) Manifests() []*manifest.Manifest {
	found := make([]*manifest.Manifest, len(p.Members))
	for index := range p.Members {
		found[index] = p.Members[index].Manifest()
	}
	return found
}

func Read(content []byte) (*Pack, error) {
	files, err := archive.Unpack(content)
	if err != nil {
		return nil, err
	}
	contents := map[string][]byte{}
	for _, file := range files {
		contents[file.Path] = file.Content
	}
	declared, err := declaration(contents)
	if err != nil {
		return nil, err
	}
	members, err := declared.members(contents)
	if err != nil {
		return nil, err
	}
	if err := checkSettings(members); err != nil {
		return nil, err
	}
	configuration, err := declared.configuration(contents)
	if err != nil {
		return nil, err
	}
	members, err = ordered(members)
	return &Pack{declared, members, configuration}, err
}

func refused(code, message string, problems fault.Problems) error {
	if len(problems) == 0 {
		return nil
	}
	return &fault.Error{Kind: fault.Validation, Code: code, Message: message, Fields: problems}
}

func (m *Manifest) members(contents map[string][]byte) ([]Member, error) {
	var problems fault.Problems
	var members []Member
	seen, keys := map[string]bool{}, map[string]bool{}
	for index, entry := range m.Plugins {
		content, present := contents[entry.File]
		problem := ""
		switch {
		case seen[entry.File]:
			problem = "is listed twice"
		case !present:
			problem = "is not in the pack"
		}
		seen[entry.File] = true
		if problem == "" {
			read, err := bundle.Read(content)
			switch {
			case err != nil:
				problem = "is not a valid plugin package: " + fault.From(err).Public()
			case keys[read.Manifest.Key]:
				problem = "repeats the plugin " + read.Manifest.Key
			default:
				keys[read.Manifest.Key] = true
				members = append(members, Member{read, entry.Settings})
			}
		}
		if problem != "" {
			problems.Check(fmt.Sprintf("plugins[%d].file", index), problem)
		}
	}
	for index, preset := range m.RolePresets {
		if !slices.ContainsFunc(members, func(member Member) bool {
			return slices.ContainsFunc(member.Manifest().RolePresets, func(known manifest.RolePreset) bool { return known.Key == preset })
		}) {
			problems.Check(fmt.Sprintf("role_presets[%d]", index), "is not a role preset of any plugin in the pack")
		}
	}
	return members, refused(CodeInvalid, "invalid pack", problems)
}

func checkSettings(members []Member) error {
	var problems fault.Problems
	for index := range members {
		declared := members[index].Manifest()
		for _, key := range sortedKeys(members[index].Settings) {
			setting := declared.Setting(key)
			problem := ""
			switch {
			case setting == nil:
				problem = "is not a setting of " + declared.Key
			case setting.Sensitive():
				problem = "is a secret and cannot travel in a pack"
			default:
				_, problem = setting.Accept(members[index].Settings[key])
			}
			if problem != "" {
				problems.Check(fmt.Sprintf("plugins[%d].settings.%s", index, key), problem)
			}
		}
	}
	return refused(codeSettingInvalid, "invalid plugin settings in the pack", problems)
}

type Configuration struct {
	Folder   string
	Packages map[string]any
}

func (c *Configuration) For(locale string) any {
	language, _, _ := strings.Cut(locale, "-")
	for _, wanted := range []string{locale, language, fallbackLocale} {
		if known, found := c.Packages[wanted]; found {
			return known
		}
	}
	return c.Packages[sortedKeys(c.Packages)[0]]
}

func (c *Configuration) Name(locale string) string {
	written, _ := c.For(locale).(map[string]any)
	if name, ok := written["name"].(string); ok {
		return name
	}
	return c.Folder
}

func (m *Manifest) configuration(contents map[string][]byte) ([]Configuration, error) {
	var problems fault.Problems
	var found []Configuration
	seen := map[string]bool{}
	for index, folder := range m.Configuration {
		path := fmt.Sprintf("configuration[%d]", index)
		folder = strings.Trim(folder, "/")
		if folder == "" || seen[folder] {
			problems.Check(path, "must be a distinct folder of the pack")
			continue
		}
		seen[folder] = true
		read := Configuration{folder, map[string]any{}}
		for _, file := range sortedKeys(contents) {
			name, inside := strings.CutPrefix(file, folder+"/")
			locale, written := strings.CutSuffix(name, ".json")
			if !inside || !written || locale == "" || strings.Contains(locale, "/") {
				continue
			}
			var decoded any
			failed := payload.Decode(contents[file], &decoded)
			if known, _ := decoded.(map[string]any); failed != nil || known["format"] != "aphel-config" {
				problems.Check(path, file+" is not an aphel-config package")
				continue
			}
			read.Packages[locale] = decoded
		}
		if len(read.Packages) == 0 {
			problems.Check(path, folder+" has no <locale>.json configuration package")
			continue
		}
		found = append(found, read)
	}
	return found, refused(CodeInvalid, "invalid pack configuration", problems)
}

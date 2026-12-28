package pending

import (
	_ "embed"
	"encoding/json"

	"aphel/access"
	"aphel/module"
)

//go:embed manifests.json
var manifests []byte

type manifest struct {
	Version     string                   `json:"version"`
	Description string                   `json:"description"`
	Events      []module.Event           `json:"events"`
	Labels      []module.PermissionLabel `json:"permission_labels"`
	Settings    []module.Setting         `json:"settings"`
	Tables      []string                 `json:"tables"`
	Migrations  []module.Migration       `json:"migrations"`
	Grants      []struct {
		Permission access.Permission `json:"permission"`
		Roles      []string          `json:"roles"`
		Reach      string            `json:"reach"`
	} `json:"grants"`
}

func init() {
	var known map[string]manifest
	if err := json.Unmarshal(manifests, &known); err != nil {
		panic(err)
	}
	for index := range Modules {
		known[Modules[index].Key].describe(&Modules[index])
	}
}

func (m manifest) describe(declared *module.Module) {
	declared.Version, declared.Description = m.Version, m.Description
	declared.Events, declared.PermissionLabels = m.Events, m.Labels
	declared.Settings, declared.Tables, declared.Migrations = m.Settings, m.Tables, m.Migrations
	for _, grant := range m.Grants {
		for index := range declared.Permissions {
			if definition := &declared.Permissions[index]; definition.Permission == grant.Permission {
				definition.Roles = grant.Roles
				definition.Reach, _ = access.ParseReach(grant.Reach)
			}
		}
	}
}

package manifest

import (
	"fmt"
	"slices"
	"strings"

	"aphel/field"
)

const longestCredentialLabel = 80

var credentialFields = map[string]int{"basic": 2, "header": 2, "bearer": 1}

func (i *inspection) settings() {
	for index := range i.Settings {
		setting := &i.Settings[index]
		path := fmt.Sprintf("settings[%d]", index)
		i.signing(path, setting)
		i.credential(path, setting)
		i.identityOrigins(path, setting)
		i.refuse(!isKey(setting.Key, longestName), path+".key", "must be a lowercase key")
		i.check(path+".type", oneOf(setting.Kind, settingKinds))
		i.choices(path, setting)
		if source := setting.OptionsFrom; source != nil {
			owner, entity, split := strings.Cut(source.Entity, ".")
			i.refuse(setting.Kind != textSetting || !split || !isKey(owner, longestKey) || !isKey(entity, longestName) || !isKey(source.Value, longestName) || !isKey(source.Label, longestName),
				path+".options_from", "needs a text setting, an entity such as plugin.entity and the value and label field keys")
		}
		i.refuse(setting.Mask != nil && (setting.Kind != textSetting || !field.Mask(*setting.Mask).Known()), path+".mask", "needs a text setting and one of "+strings.Join(field.MaskNames, ", "))
		i.refuse(setting.Sensitive() && setting.Default != nil, path+".default", "secret settings cannot have a default")
	}
	if permission := i.SettingsPermission; permission != nil {
		i.refuse(!i.declares(*permission), "settings_permission", "must be a permission declared in permissions")
	}
}

func (i *inspection) signing(path string, setting *Setting) {
	unknown := slices.ContainsFunc(setting.SigningAlgorithms, func(algorithm string) bool { return !slices.Contains(SigningAlgorithms, algorithm) })
	signs := setting.Kind == TLSIdentity || setting.Kind == SigningIdentity
	i.refuse(len(setting.SigningAlgorithms) > 0 && (!signs || unknown), path+".signing_algorithms", "must list supported algorithms on a TLS or signing identity")
	i.refuse(setting.Kind == SigningIdentity && len(setting.SigningAlgorithms) == 0, path+".signing_algorithms", "is required for a signing identity")
}

func exactOrigins(origins []string) bool {
	return len(origins) > 0 && !slices.ContainsFunc(origins, func(origin string) bool { return !ValidOrigin(origin) })
}

func (i *inspection) credential(path string, setting *Setting) {
	if setting.Kind != HTTPCredential {
		const misplaced = "is only allowed for http_credential settings"
		described := setting.CredentialScheme != nil || len(setting.CredentialLabels) > 0
		i.refuse(len(setting.HTTPOrigins) > 0, path+".http_origins", misplaced)
		i.refuse(len(setting.HTTPOrigins) == 0 && described, path+".credential_scheme", misplaced)
		return
	}
	i.refuse(!exactOrigins(setting.HTTPOrigins), path+".http_origins", "must contain exact HTTPS origins")
	if setting.CredentialScheme == nil {
		i.refuse(len(setting.CredentialLabels) > 0, path+".credential_labels", "needs credential_scheme")
		return
	}
	count := credentialFields[*setting.CredentialScheme]
	unnamed := slices.ContainsFunc(setting.CredentialLabels, func(label string) bool { return sized(label, longestCredentialLabel) != "" })
	i.refuse(count == 0, path+".credential_scheme", "must be basic, bearer or header")
	i.refuse(count > 0 && len(setting.CredentialLabels) > 0 && (len(setting.CredentialLabels) != count || unnamed), path+".credential_labels",
		"must name each field of the scheme (two for basic and header, one for bearer), up to 80 characters")
}

func (i *inspection) identityOrigins(path string, setting *Setting) {
	if setting.Kind == TLSIdentity {
		i.refuse(!exactOrigins(setting.TLSOrigins), path+".tls_origins", "must contain exact HTTPS origins without paths, credentials, queries or fragments")
		return
	}
	i.refuse(len(setting.TLSOrigins) > 0, path+".tls_origins", "is only allowed for tls_identity settings")
}

func (i *inspection) choices(path string, setting *Setting) {
	if setting.Kind != SelectSetting {
		i.refuse(len(setting.Options) > 0, path+".options", "is only allowed for select settings")
		return
	}
	i.refuse(len(setting.Options) == 0, path+".options", "is required for select settings")
	if usual, ok := setting.Default.(string); ok {
		i.refuse(!slices.ContainsFunc(setting.Options, func(option SettingOption) bool { return option.Value == usual }), path+".default", "must be one of the options")
	}
}

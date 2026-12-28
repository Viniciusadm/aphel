package manifest

import (
	"slices"
	"strings"

	"aphel/field"
	"aphel/payload"
)

const (
	SelectSetting    = "select"
	SecretSetting    = "secret"
	TLSIdentity      = "tls_identity"
	SigningIdentity  = "signing_identity"
	HTTPCredential   = "http_credential"
	textSetting      = "text"
	longestTextValue = 1000
)

var (
	settingKinds      = []string{"number", "boolean", textSetting, SelectSetting, SecretSetting, TLSIdentity, HTTPCredential, SigningIdentity}
	SigningAlgorithms = []string{"rsa_pkcs1_sha256", "rsa_pkcs1_sha512", "rsa_pkcs1_sha1", "ed25519"}
)

type Setting struct {
	TLSOrigins        []string        `json:"tls_origins,default"`
	HTTPOrigins       []string        `json:"http_origins,default"`
	CredentialScheme  *string         `json:"credential_scheme"`
	CredentialLabels  []string        `json:"credential_labels,default"`
	SigningAlgorithms []string        `json:"signing_algorithms,default"`
	Key               string          `json:"key"`
	Label             string          `json:"label"`
	Kind              string          `json:"type"`
	Default           any             `json:"default,default"`
	Min               *int64          `json:"min"`
	Max               *int64          `json:"max"`
	Help              *string         `json:"help"`
	Group             *string         `json:"group"`
	Options           []SettingOption `json:"options,default"`
	OptionsFrom       *OptionsSource  `json:"options_from"`
	Mask              *string         `json:"mask"`
}

type SettingOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type OptionsSource struct {
	_      payload.Strict
	Entity string `json:"entity"`
	Value  string `json:"value"`
	Label  string `json:"label"`
}

func (s *Setting) Sensitive() bool {
	return slices.Contains([]string{SecretSetting, TLSIdentity, HTTPCredential, SigningIdentity}, s.Kind)
}

func (s *Setting) Normalize(text string) (string, bool) {
	if len(text) > longestTextValue {
		return "", false
	}
	if s.Mask == nil || !field.Mask(*s.Mask).Known() {
		return text, true
	}
	if strings.TrimSpace(text) == "" {
		return "", true
	}
	return field.Mask(*s.Mask).Normalize(text)
}

func (m *Manifest) Setting(key string) *Setting {
	return find(m.Settings, func(known *Setting) bool { return known.Key == key })
}

func (m *Manifest) SettingDefaults() map[string]any {
	defaults := map[string]any{}
	for index := range m.Settings {
		if known := &m.Settings[index]; !known.Sensitive() && known.Default != nil {
			defaults[known.Key] = known.Default
		}
	}
	return defaults
}

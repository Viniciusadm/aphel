package module

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
)

type KeyKind string

const (
	OperationKey      KeyKind = "operation"
	EventKey          KeyKind = "event"
	VetoHookKey       KeyKind = "veto hook"
	FilterHookKey     KeyKind = "filter hook"
	ActionHookKey     KeyKind = "action hook"
	ExtensionPointKey KeyKind = "extension point"
	ReferenceKey      KeyKind = "reference kind"
)

type ContractKey struct {
	Key         string
	Kind        KeyKind
	Description string
}

type Contract struct {
	Name    string
	Version string
	Keys    []ContractKey
}

func (c Contract) Major() string {
	major, _, _ := strings.Cut(c.Version, ".")
	return major
}

func (c Contract) Requirement() string { return c.Name + "@" + c.Major() }

type HookInfo struct {
	Key         string
	Args        string
	Uses        []HookKind
	Description string
}

func (h *Hook[A]) Info() HookInfo {
	return HookInfo{Key: h.Key, Args: h.Args, Uses: []HookKind{h.Kind}, Description: h.Description}
}

func (a *App) checkContracts() error {
	owners, known := map[string]string{}, map[string]Contract{}
	for _, declared := range a.modules {
		for _, contract := range declared.Contracts {
			if same, repeated := known[contract.Name]; repeated {
				if !reflect.DeepEqual(same, contract) {
					return fmt.Errorf("contract %s is registered twice", contract.Name)
				}
				continue
			}
			known[contract.Name] = contract
			for _, key := range contract.Keys {
				if key.Kind != EventKey && !strings.HasPrefix(key.Key, strings.ReplaceAll(contract.Name, "-", "_")+".") {
					return fmt.Errorf("key %s does not belong to contract %s", key.Key, contract.Name)
				}
				if owners[key.Key] != "" {
					return fmt.Errorf("key %s is declared by %s and %s", key.Key, owners[key.Key], contract.Name)
				}
				owners[key.Key] = contract.Name
			}
		}
	}
	return nil
}

func (a *App) Provides(requirement string) bool {
	return slices.ContainsFunc(a.modules, func(declared Module) bool {
		return slices.ContainsFunc(declared.Contracts, func(contract Contract) bool { return contract.Requirement() == requirement })
	})
}

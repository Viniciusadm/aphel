package modadmin

import (
	"context"

	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/secrets"
)

type Prepared struct {
	Module  module.Module
	Values  map[string]any
	Secrets map[string]string
}

func Prepare(declared module.Module, input map[string]any) (*Prepared, []fault.Violation) {
	parsed, violations := parse(declared.Settings, nil, input)
	if len(violations) > 0 {
		return nil, violations
	}
	prepared := &Prepared{declared, Resolved(declared.Settings, parsed.values), map[string]string{}}
	var configured []string
	for name, value := range parsed.secrets {
		if value != nil {
			prepared.Secrets[name] = *value
			configured = append(configured, name)
		}
	}
	violations = missing(declared.Settings, prepared.Values, configured)
	if declared.Lifecycle.Validate != nil {
		violations = append(violations, declared.Lifecycle.Validate(prepared.Values)...)
	}
	return prepared, violations
}

func (p *Prepared) StoreSecrets(ctx context.Context, tx *database.Tx) error {
	for name, value := range p.Secrets {
		if err := secrets.Store(ctx, tx, secrets.Key{OwnerType: secretOwner, OwnerID: p.Module.Key, Name: name}, value); err != nil {
			return err
		}
	}
	return nil
}

func Unconfigured(declared module.Module) bool { return len(missing(declared.Settings, nil, nil)) > 0 }

func RecordID(key string) string { return recordID(key) }

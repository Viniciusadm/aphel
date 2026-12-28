package portable

import (
	"context"

	"aphel/contracts/configuration"
	"aphel/module"
	"aphel/objects"
	"aphel/payload"
	"aphel/record"
)

const ObjectsSection = "custom_objects"

type Object struct {
	_           payload.Strict
	Key         string  `json:"key"`
	Singular    string  `json:"label_singular"`
	Plural      string  `json:"label_plural"`
	Description *string `json:"description,omitempty"`
	Icon        *string `json:"icon,omitempty"`
	Color       *string `json:"color,omitempty"`
	Owned       *bool   `json:"owner_enabled,omitempty"`
	TitleKey    string  `json:"title_field_key,default"`
}

func (o *Object) Defaults() { o.TitleKey = objects.DefaultTitleKey }

func (o *Object) HasOwner() bool { return o.Owned == nil || *o.Owned }

type Relationship struct {
	_           payload.Strict
	Key         string `json:"key"`
	InverseKey  string `json:"inverse_key"`
	FromType    string `json:"from_type"`
	ToType      string `json:"to_type"`
	Cardinality string `json:"cardinality"`
	FromLabel   string `json:"from_label"`
	ToLabel     string `json:"to_label"`
	Required    bool   `json:"required,default,omitempty"`
	OnDelete    string `json:"on_delete,default"`
}

func (r *Relationship) Defaults() { r.OnDelete = string(objects.Restrict) }

type Objects struct {
	_             payload.Strict
	Objects       []Object       `json:"objects,default"`
	Relationships []Relationship `json:"relationships,default"`
}

func CustomObjects(whole *configuration.Package) Objects {
	declared, _ := configuration.ParseSection[Objects](whole.Section(ObjectsSection))
	return declared
}

func Registry(ctx context.Context, whole *configuration.Package) (*record.Registry, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var added []*record.Entity
	for _, declared := range CustomObjects(whole).Objects {
		if !objects.ValidKey(declared.Key) || registry.Find(objects.Prefix+declared.Key) != nil {
			continue
		}
		entity, err := objects.Entity(&objects.Object{
			Key: declared.Key, Singular: declared.Singular, Plural: declared.Plural, Description: declared.Description,
			Icon: declared.Icon, Color: declared.Color, TitleKey: objects.DefaultTitleKey, Owned: declared.HasOwner(), Active: true,
		}, &objects.Schema{})
		if err != nil {
			return nil, err
		}
		added = append(added, entity)
	}
	if len(added) == 0 {
		return registry, nil
	}
	return registry.Including(added...), nil
}

func Within(ctx context.Context, whole *configuration.Package) (context.Context, *record.Registry, error) {
	registry, err := Registry(ctx, whole)
	if err != nil {
		return ctx, nil, err
	}
	return module.WithRegistry(ctx, registry), registry, nil
}

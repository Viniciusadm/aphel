package module

import (
	"context"
	"encoding/json"
	"errors"

	"aphel/fault"
)

type Contribution struct {
	Plugin string
	Point  string
	Name   string
	Title  string
	Source string
	Data   json.RawMessage
	Call   func(ctx context.Context, input any) (json.RawMessage, error)
}

type PluginContributions func(ctx context.Context, point string) ([]Contribution, error)

func Contributions(ctx context.Context, point string) ([]Contribution, error) {
	sources, err := Extensions[PluginContributions](ctx)
	if err != nil {
		return nil, err
	}
	var found []Contribution
	for _, source := range sources {
		contributed, err := source(ctx, point)
		if err != nil {
			return nil, err
		}
		found = append(found, contributed...)
	}
	return found, nil
}

func Provider[T any](ctx context.Context) (provider T, found bool, err error) {
	declared, err := Extensions[T](ctx)
	if err != nil || len(declared) == 0 {
		return provider, false, err
	}
	return declared[0], true, nil
}

func Require[T any](ctx context.Context, code, message string) (T, error) {
	provider, found, err := Provider[T](ctx)
	if err == nil && !found {
		err = fault.New(fault.Unavailable, code, message)
	}
	return provider, err
}

type Reference struct {
	Kind       string
	Exists     func(ctx context.Context, id string) (bool, error)
	StableKey  func(ctx context.Context, id string) (string, error)
	ResolveKey func(ctx context.Context, key string) (string, error)
}

type ReferenceKeys interface {
	StableKey(ctx context.Context, kind, id string) (string, error)
	ResolveKey(ctx context.Context, kind, key string) (string, error)
}

func (r *Reference) Key(ctx context.Context, id string) (string, error) {
	if r.StableKey != nil {
		return r.StableKey(ctx, id)
	}
	if exists, err := r.Exists(ctx, id); err != nil || !exists {
		return "", err
	}
	return r.first(ctx, func(keys ReferenceKeys) (string, error) { return keys.StableKey(ctx, r.Kind, id) }, nil)
}

func (r *Reference) Resolve(ctx context.Context, key string) (string, error) {
	if r.ResolveKey != nil {
		return r.ResolveKey(ctx, key)
	}
	return r.first(ctx, func(keys ReferenceKeys) (string, error) { return keys.ResolveKey(ctx, r.Kind, key) }, r.Exists)
}

func (r *Reference) first(ctx context.Context, ask func(ReferenceKeys) (string, error), accept func(context.Context, string) (bool, error)) (string, error) {
	sources, err := Extensions[ReferenceKeys](ctx)
	if err != nil {
		return "", err
	}
	for _, source := range sources {
		found, err := ask(source)
		if err != nil {
			return "", err
		}
		if found == "" {
			continue
		}
		accepted := accept == nil
		if !accepted {
			if accepted, err = accept(ctx, found); err != nil {
				return "", err
			}
		}
		if accepted {
			return found, nil
		}
	}
	return "", nil
}

func FindReference(ctx context.Context, kind string) (*Reference, error) {
	declared, err := Extensions[*Reference](ctx)
	if err != nil {
		return nil, err
	}
	for _, known := range declared {
		if known.Kind == kind {
			return known, nil
		}
	}
	return nil, nil
}

func Exists(err error) (bool, error) {
	var known *fault.Error
	if errors.As(err, &known) && (known.Kind == fault.NotFound || known.Kind == fault.Forbidden) {
		return false, nil
	}
	return err == nil, err
}

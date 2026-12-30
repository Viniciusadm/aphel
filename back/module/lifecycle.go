package module

import (
	"context"

	"aphel/database"
	"aphel/fault"
)

type Lifecycle struct {
	Enabled   func(context.Context) error
	Disabled  func(context.Context) error
	Uninstall func(context.Context) error
	Validate  func(settings map[string]any) []fault.Violation
	Export    func(context.Context) (any, error)
	Purge     func(context.Context, *database.Tx) error
	Test      func(ctx context.Context, settings map[string]any) (*TestResult, error)
	Hints     func(context.Context) ([]Hint, error)
}

type TestResult struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Hint struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type Holders func(context.Context) (map[string]string, error)

type Dependents func(context.Context) (map[string][]string, error)

type Preparation func(context.Context, *database.DB) error

type Probe func(*App) []string

type Seed func(context.Context, *database.Tx, *App) error

func Declared[T any](app *App) []T {
	var found []T
	for _, declared := range app.modules {
		for _, extension := range declared.Extensions {
			if matched, ok := extension.(T); ok {
				found = append(found, matched)
			}
		}
	}
	return found
}

package portable

import (
	"context"
	"time"

	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
)

type Step struct {
	Item      configuration.Item
	Reference string
	Resolves  string
	Named     *Naming
	ID        string
	Subject   any
	Write     func(ctx context.Context, tx *database.Tx, run *configuration.Run) error
}

type Naming struct {
	Resolved string
	Stored   string
}

func (s *Step) naming() Naming {
	if s.Named != nil {
		return *s.Named
	}
	return Naming{s.Item.Key, s.Item.Key}
}

type Section[T any] struct {
	Name   string
	Place  int
	Read   func(ctx context.Context) (any, error)
	Check  func(ctx context.Context, whole *configuration.Package, content T, issues *Issues) error
	Steps  func(ctx context.Context, whole *configuration.Package, content T, at time.Time) ([]Step, error)
	Drop   func(ctx context.Context, content T, unavailable configuration.UnavailableFields) (kept any, removed []string)
	Finish func(ctx context.Context, tx *database.Tx, written []Step) error
}

type Issues []configuration.Issue

func (i *Issues) Add(path, code, message string) {
	*i = append(*i, configuration.Issue{Path: path, Code: code, Message: message})
}

func (i *Issues) Key(key, path string, seen map[string]bool) {
	*i = append(*i, configuration.CheckKey(key, path, seen)...)
}

func (s *Section[T]) Key() string { return s.Name }

func (s *Section[T]) Order() int { return s.Place }

func (s *Section[T]) Export(ctx context.Context) (any, error) { return s.Read(ctx) }

func (s *Section[T]) Validate(ctx context.Context, whole *configuration.Package, content any) ([]configuration.Issue, error) {
	parsed, issue := configuration.ParseSection[T](content)
	if issue != nil {
		return []configuration.Issue{*issue}, nil
	}
	var issues Issues
	err := s.Check(ctx, whole, parsed, &issues)
	return issues, err
}

func (s *Section[T]) steps(ctx context.Context, whole *configuration.Package, content any, at time.Time) ([]Step, error) {
	parsed, issue := configuration.ParseSection[T](content)
	if issue != nil {
		return nil, fault.New(fault.Validation, "", issue.Message)
	}
	return s.Steps(ctx, whole, parsed, at)
}

func (s *Section[T]) Plan(ctx context.Context, whole *configuration.Package, content any) ([]configuration.Item, error) {
	steps, err := s.steps(ctx, whole, content, time.Unix(0, 0).UTC())
	items := make([]configuration.Item, len(steps))
	for index := range steps {
		items[index] = steps[index].Item
	}
	return items, err
}

func (s *Section[T]) Apply(ctx context.Context, tx *database.Tx, run *configuration.Run) error {
	steps, err := s.steps(ctx, run.Package, run.Content, run.Applied.At)
	if err != nil {
		return err
	}
	var written []Step
	for _, step := range steps {
		executes := run.Decisions.Executes(&step.Item)
		if executes && step.Write != nil {
			if err := step.Write(ctx, tx, run); err != nil {
				return err
			}
			written = append(written, step)
		}
		if !executes && step.Item.Action != configuration.Unchanged {
			continue
		}
		if step.Resolves != "" {
			run.Applied.Resolve(step.Resolves, step.Item.Key, step.ID)
		}
		if step.Reference == "" {
			continue
		}
		if err := remember(ctx, tx, run, step.Reference, step.naming(), step.ID); err != nil {
			return err
		}
	}
	if s.Finish == nil || len(written) == 0 {
		return nil
	}
	return s.Finish(ctx, tx, written)
}

func (s *Section[T]) Prune(ctx context.Context, content any, unavailable configuration.UnavailableFields) (any, []string, error) {
	if s.Drop == nil || len(unavailable) == 0 {
		return content, nil, nil
	}
	parsed, issue := configuration.ParseSection[T](content)
	if issue != nil {
		return content, nil, nil
	}
	kept, removed := s.Drop(ctx, parsed, unavailable)
	if len(removed) == 0 {
		return content, nil, nil
	}
	plain, err := Plain(kept)
	return plain, removed, err
}

func Remember(ctx context.Context, tx *database.Tx, run *configuration.Run, kind, key, id string) error {
	return remember(ctx, tx, run, kind, Naming{key, key}, id)
}

func remember(ctx context.Context, tx *database.Tx, run *configuration.Run, kind string, named Naming, id string) error {
	keys, err := configuration.KeysOf(ctx)
	if err != nil {
		return err
	}
	run.Applied.Resolve(kind, named.Resolved, id)
	return keys.Assign(ctx, tx, kind, id, named.Stored)
}

func Plain(value any) (plain any, err error) {
	return plain, payload.Convert(value, &plain)
}

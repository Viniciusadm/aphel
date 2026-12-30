package ai

import (
	"context"
	"strings"

	"aphel/module"
	"aphel/record"
)

type Source struct {
	Type  string  `json:"record_type"`
	ID    string  `json:"record_id"`
	Label *string `json:"label"`
}

type Section struct {
	Key     string   `json:"key"`
	Data    any      `json:"data"`
	Sources []Source `json:"sources"`
}

func (s *Section) Empty() bool {
	switch data := s.Data.(type) {
	case nil:
		return true
	case []any:
		return len(data) == 0
	case map[string]any:
		return len(data) == 0
	case string:
		return strings.TrimSpace(data) == ""
	}
	return false
}

type Depth string

const (
	RecordOnly Depth = "record_only"
	Full       Depth = "full"
)

type RecordContext struct {
	Type        string
	ID          string
	Label       *string
	EntityLabel string
	Text        string
	Values      record.Values
	Sources     []Source
}

type ContextRequest struct {
	Type     string
	ID       string
	Values   record.Values
	Personal bool
	Clean    func(ctx context.Context, kind string, value any) (any, error)
}

type ContextSource struct {
	Key      string
	Applies  func(kind string) bool
	Sections func(ctx context.Context, request *ContextRequest) ([]Section, error)
}

type RecordContexts interface {
	Build(ctx context.Context, kind, id string, depth Depth) (*RecordContext, error)
}

func FindContexts(ctx context.Context) (RecordContexts, error) {
	return module.Require[RecordContexts](ctx, CodeUnavailable, disabled)
}

func filled(values record.Values, key string) *string {
	if text, ok := values[key].(string); ok && strings.TrimSpace(text) != "" {
		return &text
	}
	return nil
}

func LabelOf(values record.Values) *string {
	for _, key := range []string{"name", "display_name", "title", "label"} {
		if _, written := values[key].(string); written {
			return filled(values, key)
		}
	}
	return nil
}

func TitleOf(entity *record.Entity, values record.Values) *string {
	if entity != nil && entity.Title != "" {
		if title := filled(values, entity.Title); title != nil {
			return title
		}
	}
	return LabelOf(values)
}

func SourceOf(kind string, values record.Values) (Source, bool) {
	id, ok := values["id"].(string)
	return Source{kind, id, LabelOf(values)}, ok
}

package tagging

import (
	"context"

	"aphel/clock"
	"aphel/module"
	"aphel/payload"
)

const (
	Key                 = "tagging"
	Taggable            = "tagging.taggable"
	Classifiable        = "tagging.classifiable"
	VocabularyProvision = "tagging.vocabulary"
	TagReference        = "tagging.tag"
)

var (
	Apply  = module.Operation[TagRecord, *Tagging]{Key: "tagging.apply"}
	Remove = module.Operation[TagRecord, *Tagging]{Key: "tagging.remove"}
	List   = module.Operation[ListTags, *TagList]{Key: "tagging.list"}
	Get    = module.Operation[GetTag, *TagInfo]{Key: "tagging.get"}
)

var Contract = module.Contract{Name: "tagging", Version: "1.1.0", Keys: []module.ContractKey{
	{Key: Taggable, Kind: module.ExtensionPointKey, Description: "Entities that accept tags"},
	{Key: Classifiable, Kind: module.ExtensionPointKey, Description: "Entities that keep their own selection of terms in a references field"},
	{Key: Apply.Key, Kind: module.OperationKey, Description: "Tag a record the actor can edit"},
	{Key: Remove.Key, Kind: module.OperationKey, Description: "Remove a tag from a record the actor can edit"},
	{Key: List.Key, Kind: module.OperationKey, Description: "Tags of the organization with their usage, optionally only those allowed on a record type"},
	{Key: Get.Key, Kind: module.OperationKey, Description: "One tag by id"},
	{Key: TagReference, Kind: module.ReferenceKey, Description: "A tag"},
}}

type TagRecord struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
	TagID      string `json:"tag_id"`
}

type TagSummary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type Tagging struct {
	Changed bool         `json:"changed"`
	Tags    []TagSummary `json:"tags"`
}

type ListTags struct {
	RecordType *string `json:"record_type"`
	Vocabulary *string `json:"vocabulary"`
}

type GetTag struct {
	ID string `json:"id"`
}

type TagInfo struct {
	ID          string       `json:"id"`
	Vocabulary  string       `json:"vocabulary"`
	Name        string       `json:"name"`
	Slug        *string      `json:"slug"`
	ParentID    *string      `json:"parent_id"`
	Color       string       `json:"color"`
	RecordTypes []string     `json:"record_types"`
	UsageCount  int64        `json:"usage_count"`
	CreatedBy   *string      `json:"created_by"`
	CreatedAt   clock.Moment `json:"created_at"`
	UpdatedAt   clock.Moment `json:"updated_at"`
}

type TagList struct {
	Data []TagInfo `json:"data"`
}

type Classification struct {
	_            payload.Strict
	Entity       string   `json:"entity"`
	Field        string   `json:"field"`
	Published    *string  `json:"published"`
	Vocabularies []string `json:"vocabularies"`
	Permission   *string  `json:"manage_permission"`
}

type Term struct {
	ID         string  `json:"id"`
	Vocabulary string  `json:"vocabulary"`
	Name       string  `json:"name"`
	Slug       string  `json:"slug"`
	ParentID   *string `json:"parent_id"`
}

type Terms interface {
	Resolve(ctx context.Context, ids []string) ([]Term, error)
	Find(ctx context.Context, vocabulary, slug string) (*Term, error)
	Descendants(ctx context.Context, id string) ([]string, error)
	All(ctx context.Context, vocabulary string) ([]Term, error)
	VocabularyName(ctx context.Context, vocabulary string) (*string, error)
}

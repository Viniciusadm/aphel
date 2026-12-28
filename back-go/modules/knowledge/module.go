package knowledge

import (
	"net/http"

	"aphel/access"
	"aphel/contracts/ai"
	"aphel/contracts/aiknowledge"
	"aphel/contracts/configuration"
	"aphel/contracts/publication"
	"aphel/field"
	"aphel/httpapi"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
)

var Module = module.Module{
	Key:         "knowledge",
	Name:        "Knowledge base",
	Description: "Internal articles written by teams, reviewed and published, searched by words or by meaning, and handed to the AI as reference",
	Requires:    []string{publication.Key},
	After:       []string{ai.Key, "search"},
	Permissions: []access.Definition{
		{Permission: canRead, RecordScoped: true, Roles: []string{"admin", "manager", "member"}},
		{Permission: canCreate, RecordScoped: true, Roles: []string{"admin", "manager", "member"}, Reach: access.Team},
		{Permission: canUpdate, RecordScoped: true, Roles: []string{"admin", "manager", "member"}, Reach: access.Team},
		{Permission: canDelete, RecordScoped: true, Roles: []string{"admin", "manager"}},
		{Permission: canPublish, Roles: []string{"admin", "manager"}},
	},
	Entities:  []*record.Entity{entity()},
	Consumers: []outbox.Consumer{{Name: "knowledge.index", Accepts: listens, Consume: index}},
	Routes: func(r *httpapi.Group) {
		r.Get("/knowledge/search", answerSearch)
	},
	Extensions: []any{
		publication.Declaration{Entity: article, Permission: string(canPublish)},
		ai.Task{Key: embedTask, Tier: ai.Embedding, LabelPT: "Base de conhecimento: busca por significado", LabelEN: "Knowledge base: search by meaning"},
		&ai.VectorSource{Collection: collection, Task: embedTask, Groups: groups},
		&aiknowledge.Source{Items: allItems, ForMessage: itemsFor},
		section{},
		&configuration.References{Kind: article, PackageKeys: packageKeys, Keys: referenceKeys},
		module.Handle(aiknowledge.Search, module.Spec{
			Description: "Search the published knowledge base articles the actor can read: { query, limit? (1-10, default 5) } -> { mode: meaning|text, items: [{ article_id, title, excerpt, score }] }",
			Permission:  canRead, Effect: module.Reads, AI: true, Labels: field.Localized("Knowledge base search", "Busca na base de conhecimento"),
			Input: inputSchema, Output: outputSchema,
		}, findForTool),
	},
}

type searchQuery struct {
	Q     string  `query:"q"`
	Limit *uint32 `query:"limit"`
}

func answerSearch(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Query[searchQuery](r)
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(find(r.Context(), aiknowledge.SearchInput{Query: wanted.Q, Limit: wanted.Limit}))
}

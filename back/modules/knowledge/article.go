package knowledge

import (
	_ "embed"
	"strings"

	"aphel/access"
	"aphel/contracts/publication"
	"aphel/field"
	"aphel/record"
	"aphel/schema"
)

const (
	article    = "knowledge.article"
	draft      = "draft_"
	stateField = publication.Key + "_state"

	canRead    access.Permission = "knowledge.article.read"
	canCreate  access.Permission = "knowledge.article.create"
	canUpdate  access.Permission = "knowledge.article.update"
	canDelete  access.Permission = "knowledge.article.delete"
	canPublish access.Permission = "knowledge.publish"
)

//go:embed article.json
var declaration []byte

var labels = map[string]field.Labels{
	"title":   field.Localized("Title", "Título"),
	"summary": field.Localized("Summary", "Resumo"),
	"body":    field.Localized("Content", "Conteúdo"),
	"team_id": field.Localized("Responsible team", "Equipe responsável"),
}

func entity() *record.Entity {
	declared, err := schema.Read(declaration)
	if err != nil {
		panic(err)
	}
	built, err := declared.Entity(article, canRead)
	if err != nil {
		panic(err)
	}
	built.TeamColumn, built.Generic = "team_id", true
	built.Traits = built.Traits.With(record.Traits{
		record.PluralLabels: field.Localized("Articles", "Artigos"), record.SingularLabels: field.Localized("Article", "Artigo"),
		record.PrimaryType: nil, record.WebPath: "knowledge",
	})
	for index := range built.Fields {
		if known, ok := labels[strings.TrimPrefix(built.Fields[index].Key, draft)]; ok {
			built.Fields[index].Labels = known
		}
	}
	return built
}

type content struct{ title, summary, body string }

func written(values record.Values, key string) string {
	text, _ := values[key].(string)
	return text
}

func published(values record.Values) (content, bool) {
	return content{written(values, "title"), written(values, "summary"), written(values, "body")}, values[stateField] == publication.Published
}

func (c content) lead() string {
	if strings.TrimSpace(c.summary) == "" {
		return c.body
	}
	return c.summary
}

func (c content) whole() string {
	summary := strings.TrimSpace(c.summary)
	if summary == "" {
		return c.body
	}
	return summary + "\n\n" + c.body
}

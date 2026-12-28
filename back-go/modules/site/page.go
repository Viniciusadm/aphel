package site

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/field"
	"aphel/modules/site/blocks"
	"aphel/record"
	"aphel/schema"
)

const (
	pageEntity    = "site.page"
	pageOwnerKey  = "site"
	pagesRevision = "pages-2"
	codePage      = "site_page_invalid"
	seoImage      = "{% set ns = namespace(url='') %}{% for block in (record.blocks | from_json) or [] %}{% if not ns.url and block.image %}{% for picture in record.images or [] %}{% if picture.id == block.image %}{% set ns.url = picture | image_url(1280) %}{% endif %}{% endfor %}{% endif %}{% endfor %}{{ ns.url }}"
	questionsData = "{% set ns = namespace(items=[]) %}{% for block in (record.blocks | from_json) or [] %}{% if block.type == 'faq' %}{% for item in block['items'] %}{% if item.question and item.answer %}{% set ns.items = ns.items + [{'@type': 'Question', 'name': item.question, 'acceptedAnswer': {'@type': 'Answer', 'text': (item.answer | markdown) | string}}] %}{% endif %}{% endfor %}{% endif %}{% endfor %}{% if ns.items %}{{ {'@type': 'FAQPage', 'mainEntity': ns.items} | tojson }}{% endif %}"
)

var (
	//go:embed page.json
	pageDeclaration []byte
	//go:embed labels.json
	writtenLabels []byte
	//go:embed builtin/page.json
	usualPage string
	//go:embed builtin/page@landing.json
	landingPage string
)

func labelled(key string) field.Labels {
	var known map[string]field.Labels
	if err := json.Unmarshal(writtenLabels, &known); err != nil {
		panic(err)
	}
	return known[key]
}

func pageDefinition() *record.Entity {
	declared, err := schema.Read(pageDeclaration)
	if err != nil {
		panic(err)
	}
	built, err := declared.Entity(pageEntity, canReadPages)
	if err != nil {
		panic(err)
	}
	built.Generic = true
	built.Traits = built.Traits.With(record.Traits{record.PluralLabels: labelled("Pages"), record.SingularLabels: labelled("Page"), record.PrimaryType: nil})
	return built
}

func badPage(field, message string) error {
	return coded(codePage, "invalid site page", field, message)
}

func cleanBlocks(key, text string) (string, error) {
	normalized, err := blocks.Normalize(text)
	if err != nil {
		return "", badPage(key, err.Error())
	}
	return normalized, nil
}

func trimmed(_, text string) (string, error) { return strings.TrimSpace(text), nil }

func cleanTranslations(key, text string, clean func(key, text string) (string, error)) (string, error) {
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	content, err := blocks.Decode(text)
	if err != nil {
		return "", badPage(key, "the translations are not valid JSON")
	}
	texts, mapped := content.(object)
	if !mapped {
		return "", badPage(key, "the translations must map languages to texts")
	}
	for _, language := range sortedKeys(texts) {
		written, isText := texts[language].(string)
		if !isText {
			return "", badPage(key, "the "+language+" translation must be text")
		}
		if texts[language], err = clean(key, written); err != nil {
			return "", err
		}
	}
	return blocks.Encode(texts)
}

func savingPage(_ context.Context, _ *database.Tx, draft *record.Draft) error {
	cleaners := map[string]func(key, text string) (string, error){
		"slug": func(_, text string) (string, error) {
			slug, err := blocks.CheckSlug(text)
			if err != nil {
				return "", badPage("slug", err.Error())
			}
			return slug, nil
		},
		"draft_blocks": cleanBlocks, "draft_title": trimmed,
		"draft_blocks_translations": func(key, text string) (string, error) { return cleanTranslations(key, text, cleanBlocks) },
		"draft_title_translations":  func(key, text string) (string, error) { return cleanTranslations(key, text, trimmed) },
	}
	for _, key := range append([]string{"slug"}, sortedKeys(cleaners)...) {
		text, written := draft.Values[key].(string)
		if !written {
			continue
		}
		cleaned, err := cleaners[key](key, text)
		if err != nil {
			return err
		}
		draft.Values[key] = cleaned
	}
	return nil
}

type ownPages struct{}

func text(value string) *string { return &value }

func (ownPages) Bundles(context.Context) ([]site.Bundle, error) {
	return []site.Bundle{{
		Owner: pageOwnerKey, Name: text("Site"), Revision: pagesRevision,
		Pages: []site.Page{{
			Key: "page", Path: "/{slug}", Source: site.Source{Kind: site.Record, Entity: pageEntity, MatchField: "slug"},
			Title: text("{{ record.title }}"),
			SEO: site.SEO{
				Description: text("{{ record.seo_description or '' }}"), Image: text(seoImage), StructuredData: text(questionsData),
			},
		}},
		Exposures: []site.Exposure{{
			Entity: pageEntity, Fields: []string{"title", "slug", "blocks", "seo_description", stateField},
			Conditions: map[string]any{stateField: publication.Published}, Images: true,
		}},
		Templates: []site.Template{{Name: "site/templates/page.json", Source: usualPage}, {Name: "site/templates/page@landing.json", Source: landingPage}},
	}}, nil
}

func (ownPages) Asset(context.Context, string, string) (*site.Asset, error) { return nil, nil }

func (ownPages) Island(context.Context, string, string) ([]byte, error) { return nil, nil }

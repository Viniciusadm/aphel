package aiknowledge

import (
	"aphel/module"
	"aphel/payload"
)

type SearchInput struct {
	_     payload.Strict
	Query string  `json:"query"`
	Limit *uint32 `json:"limit"`
}

type SearchItem struct {
	ArticleID string  `json:"article_id"`
	Title     string  `json:"title"`
	Excerpt   string  `json:"excerpt"`
	Score     float64 `json:"score"`
}

type SearchOutput struct {
	Mode  string       `json:"mode"`
	Items []SearchItem `json:"items"`
}

var Search = module.Operation[SearchInput, *SearchOutput]{Key: "knowledge.search"}

package site

import (
	"context"
	"net/http"
	"regexp"

	"aphel/module"
)

const (
	Key                = "site"
	LayoutTemplate     = "layout.html"
	HomePath           = "/"
	MostPerPage        = 50
	SitemapPath        = "/sitemap.xml"
	RobotsPath         = "/robots.txt"
	ThemeLayout        = "site/theme/layout.html"
	ThemeNotFound      = "site/theme/not_found.html"
	ThemeError         = "site/theme/error.html"
	ThemeAssets        = "site/theme/assets"
	HeadPartial        = "aphel/head.html"
	IconsPartial       = "aphel/icons.html"
	BlocksTemplate     = "aphel/blocks.html"
	BlocksItems        = "aphel/blocks_items.html"
	BlocksStyle        = "aphel/blocks_style.html"
	BlocksMacros       = "aphel/blocks_macros.html"
	BlocksIcons        = "aphel/blocks_icons.html"
	BlockTypes         = "aphel/blocks"
	PageTemplate       = "aphel/template.html"
	PartTemplate       = "aphel/part.html"
	DesignEntity       = "site.design"
	DesignEdit         = "site.design.edit"
	Islands            = "site/islands"
	Cards              = "site/cards"
	APIHeader          = "x-aphel-site"
	FeedSegment        = "feed.xml"
	TermParameter      = "term"
	PrefixParameter    = "prefix"
	CustomerType       = "site.customer"
	TranslationsSuffix = "_translations"
	AppearanceEntity   = "site.appearance"
	AppearanceEdit     = "site.appearance.edit"
)

var (
	ImageWidths      = []int{320, 640, 960, 1280, 1920}
	SearchPaths      = []string{"/busca", "/search"}
	ReservedPrefixes = []string{"/conta", "/account"}
	DesignKinds      = []string{"template", "part", "pattern", "menu", "font"}
	BuiltinTemplates = []string{
		LayoutTemplate, HeadPartial, IconsPartial, BlocksTemplate, BlocksItems, BlocksStyle, BlocksMacros, BlocksIcons,
		"aphel/not_found.html", "aphel/error.html", "aphel/account.html", "aphel/appearance.html",
	}
	Contract = module.Contract{Name: "site", Version: "1.2.0"}
	embedKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

type Customer struct {
	ID       string  `json:"id"`
	Email    string  `json:"email"`
	Name     string  `json:"name"`
	Verified bool    `json:"email_verified"`
	PersonID *string `json:"person_id"`
}

type Call struct {
	Owner    string
	Path     string
	Client   *string
	Customer *Customer
}

type API func(w http.ResponseWriter, r *http.Request, call *Call) (handled bool, err error)

type Identity struct {
	Key       string
	PersonIDs []string
}

type Identifier struct {
	Labels   func(ctx context.Context) ([]map[string]string, error)
	Identify func(ctx context.Context, written string) (*Identity, error)
}

type Asset struct {
	Type    string
	Content []byte
}

type Content interface {
	Bundles(ctx context.Context) ([]Bundle, error)
	Asset(ctx context.Context, owner, path string) (*Asset, error)
	Island(ctx context.Context, owner, name string) ([]byte, error)
}

type EmbedOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type EmbedPlace struct {
	Mount  string
	Prefix string
	Locale string
}

type Embedded struct {
	HTML string
	Tags []string
}

type Embed struct {
	Kind    string
	Options func(ctx context.Context) ([]EmbedOption, error)
	Render  func(ctx context.Context, key string, place EmbedPlace) (*Embedded, error)
}

func ValidEmbedKey(key string) bool { return embedKey.MatchString(key) }

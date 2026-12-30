package blocks

type kind int

const (
	aText kind = iota
	anImage
	aLink
	aChoice
	aFlag
	someButtons
	someItems
	anEmail
	aPhone
	aVideo
	anEmbed
	aKey
	anIdentifier
	aPercent
)

type attribute struct {
	name    string
	kind    kind
	most    int
	options []string
	items   []attribute
}

func words(name string, most int) attribute { return attribute{name: name, kind: aText, most: most} }

func one(name string, options ...string) attribute {
	return attribute{name: name, kind: aChoice, options: options}
}

func plain(name string, as kind) attribute { return attribute{name: name, kind: as} }

func several(name string, most int, items ...attribute) attribute {
	return attribute{name: name, kind: someItems, most: most, items: items}
}

var (
	title     = words("title", 160)
	picture   = plain("image", anImage)
	alternate = words("alt", 300)
	align     = one("align", "center", "left")
	linked    = plain("link", aFlag)
	source    = plain("field", anIdentifier)

	icons = []string{"none", "check", "star", "heart", "clock", "phone", "map-pin", "truck", "leaf", "shield", "sparkles"}

	attributes = map[string][]attribute{
		"hero":       {title, words("subtitle", 400), picture, words("button_label", 60), plain("button_link", aLink), align},
		"text":       {words("text", 50_000), one("width", "narrow", "wide")},
		"image":      {picture, alternate, words("caption", 300), one("width", "wide", "narrow", "full")},
		"text_image": {title, words("text", 10_000), picture, alternate, one("image_side", "left", "right")},
		"buttons":    {plain("buttons", someButtons), align},
		"spacer":     {one("size", "medium", "small", "large"), plain("divider", aFlag)},
		"quote":      {words("text", 2_000), words("source", 200)},
		"code":       {words("code", 20_000), words("language", 40)},
		"callout":    {one("tone", "info", "success", "warning"), title, words("text", 4_000)},
		"gallery": {
			title, several("items", 24, picture, alternate, words("caption", 200)),
			one("layout", "grid", "carousel"), one("columns", "3", "2", "4"),
		},
		"columns": {
			title, several("items", 4, one("icon", icons...), picture, alternate, words("title", 120), words("text", 2_000),
				words("link_label", 60), plain("link", aLink)), align,
		},
		"faq":          {title, several("items", 30, words("question", 300), words("answer", 4_000))},
		"testimonials": {title, several("items", 12, words("quote", 1_000), words("name", 120), words("role", 120), picture)},
		"contact": {
			title, words("text", 1_000), plain("phone", aPhone), plain("whatsapp", aPhone), plain("email", anEmail),
			words("address", 400), words("hours", 1_000), plain("show_map", aFlag),
		},
		"video":   {plain("url", aVideo), title, words("caption", 300)},
		"embed":   {plain("url", anEmbed), title, one("height", "medium", "small", "large")},
		"form":    {title, words("text", 1_000), plain("form", aKey)},
		"booking": {title, words("text", 1_000), plain("booking", aKey)},
		"collection": {
			title, plain("owner", anIdentifier), plain("entity", anIdentifier), plain("scope_field", anIdentifier), words("scope", 36),
			one("sort", "newest", "oldest"), one("limit", "3", "6", "9", "12"), words("more_label", 60), plain("more_link", aLink),
		},
		"group": {one("inner_width", "full", "content", "wide")},
		"row":   {one("justify", "start", "center", "end", "between"), one("vertical", "center", "top", "bottom", "stretch"), plain("wrap", aFlag)},
		"stack": {one("align_items", "stretch", "start", "center", "end")},
		"grid": {
			one("layout", "1-1", "1-1-1", "1-1-1-1", "2-1", "1-2", "1-2-1", "3-2", "2-3"),
			one("vertical", "stretch", "center", "top", "bottom"), one("stack_on", "mobile", "tablet", "never"),
		},
		"cover": {
			picture, plain("image_field", anIdentifier), plain("focal_x", aPercent), plain("focal_y", aPercent),
			one("overlay", "40", "0", "20", "60", "80"), one("min_height", "medium", "small", "large", "screen"),
			one("position", "center", "bottom-left", "bottom-center", "top-left", "center-left"), plain("dark_text", aFlag),
		},
		"details":    {words("summary", 300), plain("open", aFlag)},
		"site_logo":  {one("show", "logo_and_title", "logo", "title"), plain("tagline", aFlag)},
		"site_title": {}, "site_tagline": {}, "languages": {}, "account": {}, "site_cta": {}, "breadcrumbs": {}, "social_links": {},
		"site_contact": {}, "site_footer_text": {}, "copyright": {}, "archive_description": {},
		"navigation":    {plain("menu", aKey), one("layout", "horizontal", "vertical"), one("mobile", "panel", "list")},
		"search":        {one("display", "icon", "field")},
		"template_part": {plain("part", aKey)},
		"pattern":       {plain("pattern", aKey)},
		"record_title":  {one("level", "h1", "h2", "h3", "p"), linked},
		"record_field":  {source, one("format", "text", "date", "datetime", "markdown", "number", "reading_time"), words("label", 80)},
		"record_image":  {source, one("ratio", "original", "landscape", "square", "portrait", "wide"), linked, plain("caption", aFlag)},
		"record_terms":  {one("vocabulary", "all", "categories", "tags"), one("display", "chips", "plain", "kicker")},
		"record_body":   {source},
		"record_link":   {words("label", 60)},
		"archive_title": {one("level", "h1", "h2")},
		"query": {
			one("source", "inherit", "custom"), plain("owner", anIdentifier), plain("entity", anIdentifier), one("sort", "newest", "oldest"),
			plain("order_by", anIdentifier), one("limit", "6", "3", "4", "9", "12", "24"),
			one("layout", "grid", "list", "featured", "masonry", "carousel"), one("columns", "2", "1", "3", "4"),
			plain("scope_field", anIdentifier), words("scope", 36), plain("match_field", anIdentifier), plain("exclude_current", aFlag),
			title, words("empty_text", 200),
		},
		"query_pagination": {one("display", "arrows", "numbers")},
	}

	SiteTypes = []string{
		"site_logo", "site_title", "site_tagline", "navigation", "search", "languages", "account", "site_cta", "breadcrumbs",
		"social_links", "site_contact", "site_footer_text", "copyright", "template_part", "pattern",
	}
	RecordTypes = []string{
		"record_title", "record_field", "record_image", "record_terms", "record_body", "record_link", "archive_title",
		"archive_description", "query", "query_pagination",
	}
	ContainerTypes = []string{"group", "row", "stack", "grid", "cover", "details", "query"}
)

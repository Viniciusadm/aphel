package site

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
	"sync"

	"aphel/contracts/site"
	"aphel/markup"
	"aphel/modules/site/blocks"

	state "github.com/mitsuhiko/minijinja/minijinja-go/v3/filters"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

const (
	largestJSON    = 2 << 20
	deepestJSON    = 16
	wordsPerMinute = 200
)

var (
	filters = map[string]state.FilterFunc{
		"block_classes": blockClasses, "block_style": blockStyle, "markdown": markdown, "block_toc": contents, "url_encode": encodedURL,
		"date": dated, "image_url": imageAddress, "from_json": fromJSON, "reading_time": readingTime,
	}

	renderer = sync.OnceValues(func() (*markup.Renderer, error) { return markup.NewRenderer(context.Background()) })

	headingTag = regexp.MustCompile(`(?s)<h[1-6][^>]*? id="([^"]*)"[^>]*>(.*?)</h[1-6]>`)
	anyTag     = regexp.MustCompile(`<[^>]*>`)
	skipped    = []string{"id", "type", "image", "link", "url", "code"}
)

func argument(args []value.Value, index int) value.Value {
	if index < len(args) {
		return args[index]
	}
	return value.Undefined()
}

func absent(given value.Value) bool {
	return given.IsUndefined() || given.IsNone() || given.Raw() == nil
}

func written(given value.Value) string {
	if absent(given) {
		return ""
	}
	if text, isText := given.AsString(); isText {
		return text
	}
	return given.String()
}

func untemplated(given value.Value) any {
	switch given.Kind() {
	case value.KindUndefined, value.KindNone:
		return nil
	case value.KindBool:
		known, _ := given.AsBool()
		return known
	case value.KindNumber:
		if given.IsActualFloat() {
			known, _ := given.AsFloat()
			return known
		}
		known, _ := given.AsInt()
		return known
	case value.KindSeq, value.KindIterable:
		items := []any{}
		for _, item := range given.Iter() {
			items = append(items, untemplated(item))
		}
		return items
	case value.KindMap:
		members := object{}
		for _, key := range given.Iter() {
			members[written(key)] = untemplated(given.GetItem(key))
		}
		return members
	}
	return written(given)
}

func styleOf(block value.Value) blocks.Object {
	converted, err := plain(untemplated(block.GetAttr("style")))
	if err != nil {
		return blocks.Object{}
	}
	normalized, err := blocks.NormalizeStyle(converted, blocks.OnBlock)
	if err != nil {
		return blocks.Object{}
	}
	return normalized
}

func blockClasses(_ state.State, block value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
	var classes strings.Builder
	for _, class := range blocks.Classes(styleOf(block)) {
		classes.WriteString(" " + class)
	}
	return value.FromString(classes.String()), nil
}

func blockStyle(_ state.State, block value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
	rules := blocks.Declarations(styleOf(block))
	if len(rules) == 0 {
		return value.FromString(""), nil
	}
	return value.FromSafeString(` style="` + strings.Join(rules, ";") + `"`), nil
}

func markdownOf(text, namespace string) (string, error) {
	shared, err := renderer()
	if err != nil {
		return "", err
	}
	return shared.Markdown(context.Background(), text, namespace)
}

func markdown(_ state.State, text value.Value, args []value.Value, _ map[string]value.Value) (value.Value, error) {
	html, err := markdownOf(written(text), written(argument(args, 0)))
	return value.FromSafeString(html), err
}

func contents(_ state.State, body value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
	list, _ := parsed(written(body)).([]any)
	headings := []any{}
	for _, block := range list {
		id, named := at(block, "id").(string)
		if !named || !slices.Contains([]string{"text", "text_image"}, textAt(block, "type")) {
			continue
		}
		shown, err := markdownOf(textAt(block, "text"), id)
		if err != nil {
			return value.Undefined(), err
		}
		for _, found := range headingTag.FindAllStringSubmatch(shown, -1) {
			if label := html.UnescapeString(anyTag.ReplaceAllString(found[2], "")); strings.TrimSpace(label) != "" {
				headings = append(headings, object{"id": html.UnescapeString(found[1]), "label": label})
			}
		}
	}
	return value.FromAny(headings), nil
}

func encodedURL(_ state.State, text value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
	return value.FromString(formEncoded(written(text))), nil
}

func dated(_ state.State, moment value.Value, args []value.Value, _ map[string]value.Value) (value.Value, error) {
	layout := written(argument(args, 0))
	if absent(argument(args, 0)) {
		layout = usualDate
	}
	return value.FromString(formatDate(written(moment), layout)), nil
}

func imageAddress(_ state.State, image value.Value, args []value.Value, _ map[string]value.Value) (value.Value, error) {
	address, _ := image.GetAttr("url").AsString()
	width, sized := argument(args, 0).AsInt()
	base, original := strings.CutSuffix(address, "/original")
	if !sized || !original {
		return value.FromString(address), nil
	}
	chosen := site.ImageWidths[len(site.ImageWidths)-1]
	for _, candidate := range slices.Backward(site.ImageWidths) {
		if int64(candidate) >= width {
			chosen = candidate
		}
	}
	return value.FromString(fmt.Sprintf("%s/w%d", base, chosen)), nil
}

func depth(content any) int {
	deepest := 0
	switch content := content.(type) {
	case []any:
		for _, item := range content {
			deepest = max(deepest, depth(item))
		}
		return deepest + 1
	case object:
		for _, item := range content {
			deepest = max(deepest, depth(item))
		}
		return deepest + 1
	}
	return 0
}

func fromJSON(_ state.State, text value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
	source := written(text)
	if strings.TrimSpace(source) == "" {
		return value.None(), nil
	}
	if len(source) > largestJSON {
		return value.Undefined(), fmt.Errorf("from_json: the text is larger than %d bytes", largestJSON)
	}
	content, err := blocks.Decode(source)
	if err != nil {
		return value.Undefined(), fmt.Errorf("from_json: %w", err)
	}
	if depth(content) > deepestJSON {
		return value.Undefined(), fmt.Errorf("from_json: nested deeper than %d levels", deepestJSON)
	}
	return value.FromAny(content), nil
}

func wordsIn(content any) int {
	total := 0
	switch content := content.(type) {
	case string:
		return len(strings.Fields(content))
	case []any:
		for _, item := range content {
			total += wordsIn(item)
		}
	case object:
		for key, item := range content {
			if !slices.Contains(skipped, key) {
				total += wordsIn(item)
			}
		}
	}
	return total
}

func readingTime(_ state.State, text value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
	words := wordsIn(parsed(written(text)))
	return value.FromInt(int64(max((words+wordsPerMinute-1)/wordsPerMinute, 1))), nil
}

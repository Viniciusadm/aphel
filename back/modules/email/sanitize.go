package email

import (
	"encoding/base64"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"aphel/contracts/mailboxes"
)

const (
	largestImage = 512 << 10
	largestHTML  = 2 << 20
	linkRelation = "noopener noreferrer nofollow"
)

func wordsOf(text string) map[string]bool {
	known := map[string]bool{}
	for _, word := range strings.Fields(text) {
		known[word] = true
	}
	return known
}

var (
	allowedTags = wordsOf(`a abbr acronym area article aside b bdi bdo blockquote br caption center cite code col colgroup data dd del details dfn div dl dt em
		figcaption figure font footer h1 h2 h3 h4 h5 h6 header hgroup hr i img ins kbd li map mark nav ol p pre q rp rt rtc ruby s samp small span strike strong
		sub summary sup table tbody td th thead time tr tt u ul var wbr`)
	droppedTags = wordsOf("script style title")
	voidTags    = wordsOf("area br col hr img wbr")
	schemes     = wordsOf(`bitcoin cid ftp ftps geo http https im irc ircs magnet mailto mms mx news nntp openpgp4fpr sip sms smsto ssh tel url webcal wtai xmpp`)
	addresses   = wordsOf("href src cite")
	everywhere  = wordsOf("lang title style align valign bgcolor width height")
	attributes  = map[string]map[string]bool{
		"a": wordsOf("href hreflang"), "bdo": wordsOf("dir"), "blockquote": wordsOf("cite"), "q": wordsOf("cite"), "col": wordsOf("char charoff span"),
		"colgroup": wordsOf("char charoff span"), "del": wordsOf("cite datetime"), "ins": wordsOf("cite datetime"), "hr": wordsOf("size"), "img": wordsOf("alt src"),
		"ol": wordsOf("start"), "table": wordsOf("char charoff summary cellpadding cellspacing border"), "tbody": wordsOf("char charoff"),
		"thead": wordsOf("char charoff"), "tr": wordsOf("char charoff"), "td": wordsOf("char charoff colspan headers rowspan"),
		"th": wordsOf("char charoff colspan headers rowspan scope"), "font": wordsOf("color face size"),
	}
	schemeShape = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	inlineImage = regexp.MustCompile(`(?i)<img\b[^>]*\bsrc="cid:([^"]*)"[^>]*>`)
	imageTypes  = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
	escapeText  = strings.NewReplacer("&", "&amp;", "\u00a0", "&nbsp;", "<", "&lt;", ">", "&gt;")
	escapeValue = strings.NewReplacer("&", "&amp;", "\u00a0", "&nbsp;", `"`, "&quot;")
	urlNoise    = strings.NewReplacer("\t", "", "\n", "", "\r", "")
)

func allowedAddress(written string) bool {
	written = strings.TrimFunc(urlNoise.Replace(written), func(letter rune) bool { return letter <= ' ' })
	scheme := schemeShape.FindString(written)
	return scheme == "" || schemes[strings.ToLower(strings.TrimSuffix(scheme, ":"))]
}

func cleanHTML(written string) string {
	parsed, err := html.Parse(strings.NewReader(written))
	if err != nil {
		return ""
	}
	var clean strings.Builder
	writeClean(&clean, parsed)
	return clean.String()
}

func writeClean(clean *strings.Builder, node *html.Node) {
	switch node.Type {
	case html.TextNode:
		_, _ = escapeText.WriteString(clean, node.Data)
		return
	case html.CommentNode, html.DoctypeNode:
		return
	}
	element := node.Type == html.ElementNode
	if element && droppedTags[node.Data] {
		return
	}
	kept := element && node.Namespace == "" && allowedTags[node.Data]
	if kept {
		openTag(clean, node)
	}
	if kept && voidTags[node.Data] {
		return
	}
	for child := range node.ChildNodes() {
		writeClean(clean, child)
	}
	if kept {
		clean.WriteString("</" + node.Data + ">")
	}
}

func openTag(clean *strings.Builder, node *html.Node) {
	clean.WriteString("<" + node.Data)
	for _, attribute := range node.Attr {
		if attribute.Namespace != "" || !everywhere[attribute.Key] && !attributes[node.Data][attribute.Key] || addresses[attribute.Key] && !allowedAddress(attribute.Val) {
			continue
		}
		clean.WriteString(" " + attribute.Key + `="`)
		_, _ = escapeValue.WriteString(clean, attribute.Val)
		clean.WriteString(`"`)
	}
	if node.Data == "a" {
		clean.WriteString(` rel="` + linkRelation + `"`)
	}
	clean.WriteString(">")
}

func displayable(written string, attachments []mailboxes.Attachment) *string {
	clean := cleanHTML(written)
	for _, largest := range []int{largestImage, 0} {
		shown := inlineImage.ReplaceAllStringFunc(clean, func(tag string) string {
			wanted := inlineImage.FindStringSubmatch(tag)[1]
			place := slices.IndexFunc(attachments, func(file mailboxes.Attachment) bool {
				return file.ContentID != "" && sameID(file.ContentID, wanted) && len(file.Content) <= largest && slices.Contains(imageTypes, file.Type)
			})
			if place < 0 {
				return ""
			}
			return strings.ReplaceAll(tag, "cid:"+wanted, "data:"+attachments[place].Type+";base64,"+base64.StdEncoding.EncodeToString(attachments[place].Content))
		})
		if len(shown) <= largestHTML {
			if strings.TrimSpace(shown) == "" {
				return nil
			}
			return &shown
		}
	}
	return nil
}

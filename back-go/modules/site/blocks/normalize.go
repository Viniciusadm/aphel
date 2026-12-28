package blocks

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	mostBlocks       = 600
	deepest          = 6
	longestSource    = 400_000
	mostButtons      = 3
	longestID        = 40
	longestImage     = 36
	longestEmail     = 200
	longestPhone     = 40
	longestVideo     = 300
	longestKey       = 64
	mostPluginValues = 24
	longestPluginOne = 2_000

	invalid  = "block_invalid"
	tooLarge = "blocks_too_large"
)

var (
	idShape     = regexp.MustCompile(`^[A-Za-z0-9-]{1,40}$`)
	pluginShape = regexp.MustCompile(`^[a-z0-9_]{1,64}:[a-z0-9_]{1,64}$`)
	phoneShape  = regexp.MustCompile(`^[0-9 +().-]*$`)
	keyShape    = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	ownKeys     = []string{"id", "type", "style", "children"}
)

func IsPluginType(kind string) bool { return pluginShape.MatchString(kind) }

func textOf(value any, most int, label string) (string, error) {
	written, valid := value.(string)
	if !valid && value != nil {
		return "", wrong(invalid, "%s must be text", label)
	}
	written = strings.ReplaceAll(written, "\r", "")
	if Length(written) > most {
		return "", wrong("block_text_too_long", "%s has more than %d characters", label, most)
	}
	return written, nil
}

func linkOf(value any, label string) (string, error) {
	link, valid := value.(string)
	if !valid && value != nil {
		return "", wrong(invalid, "%s must be text", label)
	}
	if link = strings.TrimSpace(link); link != "" && !IsSafeLink(link) {
		return "", wrong("block_link_invalid", "%s: use a site address such as /contact or one that starts with https://", label)
	}
	return link, nil
}

func imageOf(value any, label string) (any, error) {
	id, valid := value.(string)
	switch {
	case value == nil, valid && strings.TrimSpace(id) == "":
		return nil, nil
	case valid && len(id) <= longestImage && only(id, func(letter byte) bool { return hexadecimal(letter) || letter == '-' }):
		return strings.ToLower(id), nil
	}
	return nil, wrong(invalid, "%s is not an image", label)
}

func chosen(value any, options []string) string {
	if written, valid := value.(string); valid && slices.Contains(options, written) {
		return written
	}
	return options[0]
}

func listOf(value any, problem string) ([]any, error) {
	list, valid := value.([]any)
	if !valid && value != nil {
		return nil, wrong(invalid, "%s", problem)
	}
	return list, nil
}

func buttonsOf(value any) ([]any, error) {
	list, err := listOf(value, "buttons must be a list")
	if err != nil {
		return nil, err
	}
	clean := []any{}
	for _, item := range list {
		button, valid := item.(Object)
		if !valid {
			return nil, wrong(invalid, "a button must be an object")
		}
		label, err := textOf(button["label"], 60, "button text")
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(label) == "" {
			continue
		}
		link, err := linkOf(button["link"], "button link")
		if err != nil {
			return nil, err
		}
		clean = append(clean, Object{"label": label, "link": link, "style": chosen(button["style"], []string{"primary", "secondary"})})
	}
	if len(clean) > mostButtons {
		return nil, wrong("blocks_too_many_buttons", "a buttons block has at most %d buttons", mostButtons)
	}
	return clean, nil
}

func itemsOf(value any, declared *attribute) ([]any, error) {
	list, err := listOf(value, "items must be a list")
	if err != nil {
		return nil, err
	}
	if len(list) > declared.most {
		return nil, wrong("blocks_too_many_items", "this block has at most %d items", declared.most)
	}
	clean := make([]any, len(list))
	for index, item := range list {
		source, valid := item.(Object)
		if !valid {
			return nil, wrong(invalid, "an item must be an object")
		}
		if clean[index], err = attributesOf(source, declared.items); err != nil {
			return nil, err
		}
	}
	return clean, nil
}

func emailOf(value any) (string, error) {
	email := strings.TrimSpace(Text(value))
	user, domain, split := strings.Cut(email, "@")
	if email != "" && (Length(email) > longestEmail || strings.ContainsFunc(email, unicode.IsSpace) || !split || user == "" || !strings.Contains(domain, ".")) {
		return "", wrong("block_email_invalid", "the e-mail address is not valid")
	}
	return email, nil
}

func phoneOf(value any) (string, error) {
	phone := strings.TrimSpace(Text(value))
	if len(phone) > longestPhone || !phoneShape.MatchString(phone) {
		return "", wrong("block_phone_invalid", "a phone number has only digits, spaces and + ( ) -")
	}
	return phone, nil
}

func mediaOf(value any, clean Object, idKey string, longest int, find func(string) *Media, failure error) (string, error) {
	address := strings.TrimSpace(Text(value))
	clean["provider"], clean[idKey] = nil, nil
	if address == "" {
		return address, nil
	}
	found := find(address)
	if found == nil || Length(address) > longest {
		return "", failure
	}
	clean["provider"], clean[idKey] = found.Provider, found.ID
	return address, nil
}

func keyOf(value any, label string, allowed func(byte) bool) (string, error) {
	key := strings.TrimSpace(Text(value))
	if len(key) > longestKey || !only(key, allowed) {
		return "", wrong(invalid, "%s is not a valid choice", label)
	}
	return key, nil
}

func percentOf(value any) int {
	number, valid := numeric(value)
	if !valid {
		return 50
	}
	return int(math.Round(min(max(number, 0), 100)))
}

func attributeOf(value any, declared *attribute, clean Object) (any, error) {
	name := declared.name
	switch declared.kind {
	case aText:
		return textOf(value, declared.most, name)
	case anImage:
		return imageOf(value, name)
	case aLink:
		return linkOf(value, name)
	case aChoice:
		return chosen(value, declared.options), nil
	case aFlag:
		return value == true, nil
	case someButtons:
		return buttonsOf(value)
	case someItems:
		return itemsOf(value, declared)
	case anEmail:
		return emailOf(value)
	case aPhone:
		phone, err := phoneOf(value)
		clean[name+"_display"] = PhoneDisplay(phone)
		return phone, err
	case aVideo:
		return mediaOf(value, clean, "video_id", longestVideo, VideoOf, wrong("block_video_invalid", "paste the link of a YouTube or Vimeo video"))
	case anEmbed:
		return mediaOf(value, clean, "embed_id", longestLink, EmbedOf,
			wrong("block_embed_invalid", "paste the link of a Google Forms, Typeform, Tally, Jotform or Calendly page"))
	case aKey:
		return keyOf(value, name, func(letter byte) bool { return alphanumeric(letter) || letter == '-' || letter == '_' })
	case anIdentifier:
		return keyOf(value, name, identifier)
	}
	return percentOf(value), nil
}

func attributesOf(source Object, declared []attribute) (Object, error) {
	clean := Object{}
	for index := range declared {
		value, err := attributeOf(source[declared[index].name], &declared[index], clean)
		if err != nil {
			return nil, err
		}
		clean[declared[index].name] = value
	}
	return clean, nil
}

func pluginAttributes(block Object) (Object, error) {
	clean := Object{}
	for _, key := range sortedKeys(block) {
		if slices.Contains(ownKeys, key) {
			continue
		}
		if !keyShape.MatchString(key) || len(clean) >= mostPluginValues {
			return nil, wrong(invalid, "%s is not a valid block setting", key)
		}
		switch value := block[key].(type) {
		case string:
			written, err := textOf(value, longestPluginOne, key)
			if err != nil {
				return nil, err
			}
			clean[key] = written
		case Object, []any:
			return nil, wrong(invalid, "%s must be text, a number or yes/no", key)
		default:
			clean[key] = value
		}
	}
	return clean, nil
}

type normalizer struct{ count int }

func (n *normalizer) block(value any, index, depth int) (Object, error) {
	block, valid := value.(Object)
	if !valid {
		return nil, wrong(invalid, "each block must be an object")
	}
	kind, valid := block["type"].(string)
	if !valid {
		return nil, wrong(invalid, "each block needs a type")
	}
	declared, known := attributes[kind]
	plugin := IsPluginType(kind)
	if !known && !plugin {
		return nil, nil
	}
	if n.count++; n.count > mostBlocks && !plugin {
		return nil, wrong("blocks_too_many_blocks", "at most %d blocks are allowed", mostBlocks)
	}
	var clean Object
	var err error
	if plugin {
		clean, err = pluginAttributes(block)
	} else {
		clean, err = attributesOf(block, declared)
	}
	if err != nil {
		return nil, err
	}
	clean["id"], clean["type"] = "block-"+strconv.Itoa(index), kind
	if id := Text(block["id"]); idShape.MatchString(id) {
		clean["id"] = id
	}
	if clean["style"], err = NormalizeStyle(block["style"], OnBlock); err != nil {
		return nil, err
	}
	if slices.Contains(ContainerTypes, kind) {
		clean["children"], err = n.children(block["children"], depth+1)
	}
	return clean, err
}

func (n *normalizer) children(value any, depth int) ([]any, error) {
	if depth >= deepest {
		return nil, wrong("blocks_too_deep", "blocks can be nested at most %d levels deep", deepest)
	}
	list, err := listOf(value, "children must be a list")
	if err != nil {
		return nil, err
	}
	return n.list(list, depth)
}

func (n *normalizer) list(list []any, depth int) ([]any, error) {
	clean := []any{}
	for index, item := range list {
		block, err := n.block(item, index, depth)
		if err != nil {
			return nil, err
		}
		if block != nil {
			clean = append(clean, block)
		}
	}
	return clean, nil
}

func List(list []any) ([]any, error) { return new(normalizer).list(list, 0) }

func Normalize(source string) (string, error) {
	if strings.TrimSpace(source) == "" {
		return "[]", nil
	}
	oversized := wrong(tooLarge, "the content is too large; split it into smaller parts")
	if Length(source) > longestSource {
		return "", oversized
	}
	parsed, err := Decode(source)
	if err != nil {
		return "", wrong(invalid, "the blocks are not valid JSON")
	}
	list, valid := parsed.([]any)
	if !valid {
		return "", wrong(invalid, "the blocks must be a list")
	}
	clean, err := List(list)
	if err != nil {
		return "", err
	}
	written, err := Encode(clean)
	if err == nil && Length(written) > longestSource {
		return "", oversized
	}
	return written, err
}

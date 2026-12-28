package whatsapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"aphel/contracts/messaging"
	"aphel/payload"
	"aphel/text"
)

const (
	signatureHeader = "x-hub-signature-256"

	longestBody  = 4096
	longestError = 300
)

var (
	challengeShape = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	kindShape      = regexp.MustCompile(`^[a-z_]{0,32}$`)

	mediaKinds = []string{"image", "audio", "video", "document", "sticker"}
	states     = []string{"sent", "delivered", "read", "failed"}

	bodies = map[string][][]string{
		"text":        {{"text", "body"}},
		"button":      {{"button", "text"}},
		"interactive": {{"interactive", "button_reply", "title"}, {"interactive", "list_reply", "title"}},
		"image":       {{"image", "caption"}},
		"video":       {{"video", "caption"}},
		"document":    {{"document", "caption"}, {"document", "filename"}},
		"reaction":    {{"reaction", "emoji"}},
		"location":    {{"location", "name"}, {"location", "address"}},
	}
	choices = [][]string{{"interactive", "button_reply", "id"}, {"interactive", "list_reply", "id"}, {"button", "payload"}}
)

func signed(secret string, body []byte, header string) bool {
	given, prefixed := strings.CutPrefix(strings.TrimSpace(header), "sha256=")
	expected, err := hex.DecodeString(given)
	digest := hmac.New(sha256.New, []byte(secret))
	digest.Write(body)
	return prefixed && err == nil && hmac.Equal(digest.Sum(nil), expected)
}

func verify(connection *messaging.Connection, query map[string]string) (string, error) {
	token, err := connection.Credentials.Require(verifyToken)
	if err != nil {
		return "", err
	}
	challenge := query["hub.challenge"]
	same := subtle.ConstantTimeCompare([]byte(token), []byte(query["hub.verify_token"])) == 1
	if query["hub.mode"] != "subscribe" || !same || !challengeShape.MatchString(challenge) {
		return "", messaging.Refused("whatsapp_invalid_verify_token", "invalid verify token")
	}
	return challenge, nil
}

func clean(written string, most int) string {
	visible := strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) && letter != '\n' && letter != '\t' {
			return -1
		}
		return letter
	}, written)
	return strings.TrimSpace(text.Cut(visible, most))
}

func firstText(value any, paths [][]string) (string, bool) {
	for _, path := range paths {
		if found, ok := textAt(value, path...); ok {
			return found, true
		}
	}
	return "", false
}

func cleanAt(value any, path ...string) *string {
	found, ok := textAt(value, path...)
	if !ok {
		return nil
	}
	found = clean(found, longestExternalID)
	return &found
}

func bodyOf(message any, kind string) string {
	if body, ok := firstText(message, bodies[kind]); ok {
		return clean(body, longestBody)
	}
	latitude, longitude := at(message, "location", "latitude"), at(message, "location", "longitude")
	if kind != "location" || latitude == nil || longitude == nil {
		return ""
	}
	first, err := payload.Encode(latitude)
	if err != nil {
		return ""
	}
	second, err := payload.Encode(longitude)
	if err != nil {
		return ""
	}
	return string(first) + ", " + string(second)
}

func secondsAt(value any) *int64 {
	written, _ := textAt(value, "timestamp")
	at, err := strconv.ParseInt(strings.TrimSpace(written), 10, 64)
	if err != nil {
		return nil
	}
	return &at
}

func attachmentsOf(message any, kind string) []messaging.Attachment {
	reference, given := textAt(message, kind, "id")
	if !slices.Contains(mediaKinds, kind) || !given {
		return []messaging.Attachment{}
	}
	found := messaging.Attachment{Kind: kind, MediaRef: &reference, Filename: cleanAt(message, kind, "filename")}
	if mime, told := textAt(message, kind, "mime_type"); told {
		found.MimeType = &mime
	}
	return []messaging.Attachment{found}
}

func messageOf(received any, names map[string]string) *messaging.Inbound {
	id, identified := textAt(received, "id")
	from, _ := textAt(received, "from")
	digits := text.Digits(from)
	if !identified || digits == "" {
		return nil
	}
	kind, told := textAt(received, "type")
	if !told || !kindShape.MatchString(kind) {
		kind = "unsupported"
	}
	found := &messaging.Inbound{
		ExternalID: clean(id, longestExternalID), From: "+" + digits, Body: bodyOf(received, kind), Type: kind,
		InReplyTo: cleanAt(received, "context", "id"), References: []string{}, SentAt: secondsAt(received), Attachments: attachmentsOf(received, kind),
	}
	if name := clean(names[from], longestExternalID); name != "" {
		found.FromName = &name
	}
	if choice, ok := firstText(received, choices); ok {
		choice = clean(choice, longestExternalID)
		found.OptionID = &choice
	}
	return found
}

func statusOf(received any) *messaging.StatusUpdate {
	id, identified := textAt(received, "id")
	state, _ := textAt(received, "status")
	if !identified || !slices.Contains(states, state) {
		return nil
	}
	found := &messaging.StatusUpdate{ExternalID: clean(id, longestExternalID), Status: state, At: secondsAt(received)}
	if problems := listAt(received, "errors"); len(problems) > 0 {
		code, _ := at(problems[0], "code").(int64)
		title, _ := firstText(problems[0], [][]string{{"title"}, {"message"}})
		problem := clean(fmt.Sprintf("%d %s", code, title), longestError)
		found.Error = &problem
	}
	return found
}

func namesOf(value any) map[string]string {
	names := map[string]string{}
	for _, contact := range listAt(value, "contacts") {
		id, identified := textAt(contact, "wa_id")
		name, named := textAt(contact, "profile", "name")
		if _, known := names[id]; identified && named && !known {
			names[id] = name
		}
	}
	return names
}

func collect(into *messaging.WebhookBatch, value any) {
	names := namesOf(value)
	for _, received := range listAt(value, "messages") {
		if message := messageOf(received, names); message != nil {
			into.Messages = append(into.Messages, *message)
		}
	}
	for _, received := range listAt(value, "statuses") {
		if status := statusOf(received); status != nil {
			into.Statuses = append(into.Statuses, *status)
		}
	}
}

func parse(received any, number string) *messaging.WebhookBatch {
	found := &messaging.WebhookBatch{}
	for _, entry := range listAt(received, "entry") {
		for _, change := range listAt(entry, "changes") {
			field, _ := textAt(change, "field")
			receiver, _ := textAt(change, "value", "metadata", numberKey)
			if field == "messages" && receiver == number {
				collect(found, at(change, "value"))
			}
		}
	}
	return found
}

func read(connection *messaging.Connection, headers map[string]string, body []byte) (*messaging.WebhookBatch, error) {
	secret, err := connection.Credentials.Require(appSecret)
	if err != nil {
		return nil, err
	}
	if !signed(secret, body, headers[signatureHeader]) {
		return nil, messaging.Refused("whatsapp_invalid_signature", "invalid signature")
	}
	number, err := numberOf(connection.Config)
	if err != nil {
		return nil, err
	}
	var received any
	if payload.Decode(body, &received) != nil {
		return nil, messaging.Refused("whatsapp_invalid_payload", "the body is not JSON")
	}
	return parse(received, number), nil
}

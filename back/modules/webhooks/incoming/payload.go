package incoming

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"aphel/fault"
	"aphel/payload"
	"aphel/text"
)

const (
	largestBody   = 256 * 1024
	largestLogged = 8 * 1024
	longestHeader = 512
	unknownFormat = "unsupported Content-Type; send application/json or application/x-www-form-urlencoded"
	jsonProblem   = "invalid JSON body: "
	formMedia     = "application/x-www-form-urlencoded"
	jsonMedia     = "application/json"
	jsonSuffix    = "+json"
	plainMedia    = "text/plain"
	listSuffix    = "[]"
	lostCharacter = "\uFFFD"
)

var loggedHeaders = []string{
	"content-type", "content-length", "user-agent", "origin", "referer", "x-forwarded-for", "x-real-ip", "x-request-id",
	"x-aphel-delivery", "x-aphel-event", "x-github-event", "x-github-delivery",
}

func headersToLog(headers http.Header) map[string]string {
	logged := map[string]string{}
	for name, values := range headers {
		if name = strings.ToLower(name); slices.Contains(loggedHeaders, name) && len(values) > 0 {
			logged[name] = text.Cut(values[len(values)-1], longestHeader)
		}
	}
	return logged
}

func bodyToLog(body []byte) (logged string, truncated bool) {
	logged = strings.ToValidUTF8(string(body), lostCharacter)
	if len(logged) <= largestLogged {
		return logged, false
	}
	return strings.ToValidUTF8(logged[:largestLogged], ""), true
}

func parseBody(contentType string, body []byte) (any, error) {
	media, _, _ := strings.Cut(contentType, ";")
	switch media = strings.ToLower(strings.TrimSpace(media)); {
	case media == formMedia:
		return parseForm(string(body)), nil
	case media != "" && media != jsonMedia && media != plainMedia && !strings.HasSuffix(media, jsonSuffix):
		return nil, errors.New(unknownFormat)
	case strings.Trim(string(body), " \t\n\f\r") == "":
		return map[string]any{}, nil
	}
	var content any
	if err := payload.Decode(body, &content); err != nil {
		return nil, errors.New("the body is not valid JSON: " + strings.TrimPrefix(fault.From(err).Message, jsonProblem))
	}
	switch content.(type) {
	case map[string]any, []any:
		return content, nil
	}
	return nil, errors.New("the JSON body must be an object or an array")
}

func parseForm(body string) map[string]any {
	content := map[string]any{}
	for part := range strings.SplitSeq(body, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		key, value = unescaped(key), unescaped(value)
		for strings.HasSuffix(key, listSuffix) {
			key = strings.TrimSuffix(key, listSuffix)
		}
		switch known := content[key].(type) {
		case nil:
			content[key] = value
		case []any:
			content[key] = append(known, value)
		default:
			content[key] = []any{known, value}
		}
	}
	return content
}

func unescaped(written string) string {
	plain, err := url.QueryUnescape(written)
	if err != nil {
		return written
	}
	return strings.ToValidUTF8(plain, lostCharacter)
}

package incoming

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"aphel/contracts/webhooks"
)

func TestSignatures(t *testing.T) {
	const secret, body = "whsec_test", `{"a":1}`
	header := webhooks.Headers("d", "e", secret, body)[2].Value
	now := time.Now()
	if verified, problem := verify(secret, header, []byte(body), now, 300); problem != "" || verified == nil {
		t.Fatal(problem)
	}
	stamp, digest, _ := strings.Cut(header, ",")
	for _, one := range []struct {
		header, body string
		at           time.Time
		problem      string
	}{
		{"", body, now, signatureMissing}, {"t=x,v1=ab", body, now, signatureMalformed}, {"v1=ab", body, now, signatureMalformed},
		{stamp + ",v1=zz", body, now, signatureMalformed}, {stamp, body, now, signatureMalformed},
		{header, body, now.Add(301 * time.Second), signatureOutside}, {header, body, now.Add(-301 * time.Second), signatureOutside},
		{header, body + " ", now, signatureMismatch}, {stamp + ",v1=ab", body, now, signatureMismatch}, {stamp + ",v1=ab," + digest, body, now, ""},
	} {
		if _, problem := verify(secret, one.header, []byte(one.body), one.at, 300); problem != one.problem {
			t.Errorf("%q: %q", one.header, problem)
		}
	}
}

func TestPaths(t *testing.T) {
	content := map[string]any{"payload": map[string]any{"a b": []any{"x", map[string]any{"c": 2.0}}}, "actions": []any{map[string]any{"id": "7"}}}
	for written, expected := range map[string]any{`$.payload["a b"][1].c`: 2.0, `$.payload['a b'][0]`: "x", `$.actions[0].id`: "7"} {
		parsed, err := parsePath(written)
		if err != nil {
			t.Fatal(written, err)
		}
		if value, found := parsed.lookup(content); !found || value != expected {
			t.Error(written, value)
		}
	}
	for _, written := range []string{"payload", "$payload", "$.", "$.a[", "$.a[x]", `$.a[""]`, "$.a]", "$." + strings.Repeat("a", 200)} {
		if _, err := parsePath(written); err == nil {
			t.Error(written, "was accepted")
		}
	}
	for written, valid := range map[string]bool{"$.payload.a": true, "$.actions[0].id": true, "$.actions[1].id": false, "$.actions": false, "$.other": false, "$": false} {
		parsed, err := parsePath(written)
		if err != nil || (parsed.problem(1) == "") != valid {
			t.Error(written, err)
		}
	}
}

func TestExpressions(t *testing.T) {
	content := map[string]any{"payload": map[string]any{"name": "Ana", "tags": []any{"a", nil, true, 3.0}, "deep": map[string]any{}}}
	for _, one := range []struct {
		written, value any
		found          bool
	}{
		{"$.payload.name", "Ana", true}, {"$.payload.none", nil, false}, {"plain", "plain", true}, {5.0, 5.0, true}, {nil, nil, true},
		{" Hi {{ $.payload.name }}: {{$.payload.tags}}{{$.payload.deep}} ", "Hi Ana: a, true, 3", true},
	} {
		parsed, err := parseExpression(one.written)
		if err != nil {
			t.Fatal(err)
		}
		if value, found := parsed.evaluate(content); found != one.found || value != one.value {
			t.Error(one.written, value, found)
		}
	}
	for _, written := range []any{[]any{}, map[string]any{}, "a {{ $.b", "{{ b }}"} {
		if _, err := parseExpression(written); err == nil {
			t.Error(written, "was accepted")
		}
	}
}

func TestBodies(t *testing.T) {
	for _, one := range []struct {
		media, body string
		expected    any
	}{
		{"application/x-www-form-urlencoded", "a=1&b%5B%5D=x&b[]=y+z&c", map[string]any{"a": "1", "b": []any{"x", "y z"}, "c": ""}},
		{"application/json; charset=utf-8", `{"a":"b"}`, map[string]any{"a": "b"}}, {"application/vnd.x+json", `["b"]`, []any{"b"}}, {"", "  ", map[string]any{}},
		{"text/plain", `"b"`, nil}, {"application/json", "{", nil}, {"text/html", "{}", nil},
	} {
		content, err := parseBody(one.media, []byte(one.body))
		if (err == nil) != (one.expected != nil) || err == nil && !reflect.DeepEqual(content, one.expected) {
			t.Error(one.media, one.body, content, err)
		}
	}
}

func TestLogsKeepOnlySafeParts(t *testing.T) {
	logged := headersToLog(http.Header{"Authorization": {"secret"}, "Cookie": {"secret"}, "User-Agent": {strings.Repeat("a", 5000)}})
	if len(logged) != 1 || len(logged["user-agent"]) != longestHeader {
		t.Error(logged)
	}
	if body, truncated := bodyToLog([]byte(strings.Repeat("é", largestLogged))); !truncated || len(body) > largestLogged || strings.Contains(body, lostCharacter) {
		t.Error(len(body), truncated)
	}
}

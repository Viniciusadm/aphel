package guest

import (
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"aphel/fault"
)

func TestEveryImportedFunctionIsServed(t *testing.T) {
	contract, err := os.ReadFile("../../../../sdk/rust/aphel-plugin-sdk/wit/plugin.wit")
	if err != nil {
		t.Skip("the plugin contract is not available")
	}
	_, host, found := strings.Cut(string(contract), "interface host {")
	if !found {
		t.Fatal("the contract has no host interface")
	}
	host, _, _ = strings.Cut(host, "\n}")
	declared := regexp.MustCompile(`(?m)^\s*%?([a-z][a-z0-9-]*): func\(`).FindAllStringSubmatch(host, -1)
	if len(declared) == 0 {
		t.Fatal("no functions found in the contract")
	}
	for _, name := range declared {
		if functions[name[1]] == nil {
			t.Errorf("%s is not served", name[1])
		}
	}
	if len(declared) != len(functions) {
		t.Errorf("the contract has %d functions, %d are served", len(declared), len(functions))
	}
}

func TestCredentialHeaders(t *testing.T) {
	for written, want := range map[string]string{
		`{"scheme":"bearer","token":"abc"}`:                  "authorization: Bearer abc",
		`{"scheme":"basic","username":"u","password":"p"}`:   "authorization: Basic dTpw",
		`{"scheme":"header","name":"X-Api-Key","value":"k"}`: "x-api-key: k",
	} {
		if name, value, err := CredentialHeader(written); err != nil || name+": "+value != want {
			t.Errorf("%s: got %s: %s, %v", written, name, value, err)
		}
	}
	for _, written := range []string{
		`{}`, `{"scheme":"bearer","token":"a b"}`, `{"scheme":"basic","username":"a:b","password":"p"}`,
		`{"scheme":"header","name":"Host","value":"x"}`, `{"scheme":"header","name":"Idempotency-Key","value":"x"}`,
		`{"scheme":"bearer","token":"a","name":"x","value":"y"}`, `{"scheme":"bearer","token":"a","other":1}`,
	} {
		if _, _, err := CredentialHeader(written); err == nil {
			t.Errorf("%s was accepted", written)
		}
	}
}

func TestCommandsKeepTheirDefaultsAndRefuseUnknownKeys(t *testing.T) {
	read, err := readCommand([]byte(`{"kind":"email","to":"a@example.com","subject":"s","text":"t"}`))
	if err != nil || read.(*letter).Purpose != transactional {
		t.Fatalf("got %+v, %v", read, err)
	}
	read, err = readCommand([]byte(`{"kind":"http","method":"POST","url":"https://example.com","headers":[["a","b"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	written, err := json.Marshal(read)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"kind":"http","on_response":null,"context":{},"client_identity":null,"authentication":null,"method":"POST","url":"https://example.com","headers":[["a","b"]],"body":null}`
	if string(written) != want {
		t.Fatalf("got %s", written)
	}
	if again, err := readCommand(written); err != nil || !same(written, encode(t, again)) {
		t.Fatalf("a stored command does not read back: %v", err)
	}
	for _, refused := range []string{
		`{"kind":"wipe"}`, `[]`, `{"kind":"delete","record_type":"contact"}`, `{"kind":"delete","record_type":"contact","id":"1","more":1}`,
		`{"kind":"http","method":"GET","url":"https://example.com","headers":[["a"]]}`,
	} {
		if _, err := readCommand([]byte(refused)); !fault.Is(err, codeEffectInvalid) {
			t.Errorf("%s: got %v", refused, err)
		}
	}
}

func encode(t *testing.T, value any) json.RawMessage {
	t.Helper()
	written, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return written
}

func TestBatchReferencesPointBackwards(t *testing.T) {
	parsed, err := parse(`{"contact_id":{"$ref":0},"lines":[{"id":{"$ref":1}}],"total":12345678901234567}`)
	if err != nil {
		t.Fatal(err)
	}
	known, err := resolved(parsed, []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if written := string(encode(t, known)); written != `{"contact_id":"a","lines":[{"id":"b"}],"total":12345678901234567}` {
		t.Fatalf("got %s", written)
	}
	for _, refused := range []string{`{"a":{"$ref":2}}`, `{"a":{"$ref":-1}}`, `{"a":{"$ref":"x"}}`} {
		parsed, _ := parse(refused)
		if _, err := resolved(parsed, []string{"a", "b"}); err == nil {
			t.Errorf("%s was accepted", refused)
		}
	}
}

func TestBatchFailuresNameTheMutation(t *testing.T) {
	failure := fault.From(at(2, fault.Field("invalid record values", "name", "is required")))
	if failure.Message != "mutations[2]: invalid record values" || failure.Fields[0].Field != "mutations[2].name" || failure.CodeName() == "" {
		t.Fatalf("got %+v", failure)
	}
	hidden := fault.New(fault.Internal, "", "secret")
	if at(0, hidden) != error(hidden) {
		t.Fatal("an internal failure must stay as it is")
	}
}

func TestDeferredAnswersHideTransportErrors(t *testing.T) {
	if written := string(encode(t, outcomeOf(nil))); written != `{"outcome":"unknown","status":null,"headers":[],"body":[],"error":"plugin_http_outcome_unknown"}` {
		t.Fatalf("got %s", written)
	}
	if written := string(encode(t, outcomeOf(&HTTPResponse{Status: 422, Body: []byte("no")}))); written != `{"outcome":"response","status":422,"headers":[],"body":[110,111]}` {
		t.Fatalf("got %s", written)
	}
}

func TestOriginsAndNames(t *testing.T) {
	address, _ := url.Parse("https://API.example.com:443/path")
	if err := originAllowed(address, []string{"https://api.example.com"}); err != nil {
		t.Fatal(err)
	}
	plain, _ := url.Parse("http://api.example.com/")
	if originAllowed(plain, []string{"https://api.example.com"}) == nil {
		t.Fatal("plain HTTP was accepted")
	}
	if got := safeName("relatório \"final\".pdf\r\n"); got != "relatriofinal.pdf" {
		t.Fatalf("got %q", got)
	}
	if !Satisfies("payments@1", "payments") || Satisfies("payments@1", "payments@2") || Satisfies("payments_x@1", "payments") {
		t.Fatal("contracts are matched wrongly")
	}
}

func TestOnlyDeclaredConditionsMakeRetriesSafe(t *testing.T) {
	hook := &call{inHook: true}
	if !fault.Is(hook.writable(), codeWriteInHook) {
		t.Fatal("a hook could write")
	}
	if !fault.Is((&call{readOnly: true}).direct(), codeReadOnly) || !fault.Is((&call{retryable: true}).direct(), codeEffectRequired) {
		t.Fatal("a direct write was accepted")
	}
	if (&call{}).direct() != nil {
		t.Fatal("a route must be able to write")
	}
}

package guest

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"

	"aphel/access"
	"aphel/fault"
	"aphel/identity"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/outbound"
	"aphel/payload"
	"aphel/records"
)

const (
	codeEffectInvalid     = "plugin_effect_invalid"
	codeEffectUnsupported = "plugin_effect_not_supported"
	transactional         = "transactional"
	sendsEmail            = access.Permission("emails.send")
	longestSubject        = 200
	largestLetter         = 100 << 10
)

type command interface {
	check(ctx context.Context, plugin *catalog.Plugin) error
	run(ctx context.Context, plugin *catalog.Plugin, effect string) error
}

type create struct {
	_          payload.Strict
	Kind       string `json:"kind"`
	RecordType string `json:"record_type"`
	Values     any    `json:"values"`
}

type update struct {
	_          payload.Strict
	Kind       string `json:"kind"`
	RecordType string `json:"record_type"`
	ID         string `json:"id"`
	Values     any    `json:"values"`
}

type removal struct {
	_          payload.Strict
	Kind       string `json:"kind"`
	RecordType string `json:"record_type"`
	ID         string `json:"id"`
}

type keep struct {
	_          payload.Strict
	Kind       string `json:"kind"`
	Collection string `json:"collection"`
	ID         string `json:"id"`
	Value      any    `json:"value"`
}

type forget struct {
	_          payload.Strict
	Kind       string `json:"kind"`
	Collection string `json:"collection"`
	ID         string `json:"id"`
}

type emission struct {
	_          payload.Strict
	Kind       string  `json:"kind"`
	Name       string  `json:"name"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
	Payload    any     `json:"payload"`
}

type invocation struct {
	_         payload.Strict
	Kind      string `json:"kind"`
	Operation string `json:"operation"`
	Input     any    `json:"input"`
}

type notice struct {
	_          payload.Strict
	Kind       string  `json:"kind"`
	Name       string  `json:"name"`
	Recipient  string  `json:"recipient_user_id"`
	Title      string  `json:"title"`
	Body       *string `json:"body"`
	RecordType *string `json:"record_type"`
	RecordID   *string `json:"record_id"`
	Link       *string `json:"link"`
	Data       any     `json:"data,default"`
	DedupeKey  *string `json:"dedupe_key"`
}

func (n *notice) Defaults() { n.Data = map[string]any{} }

type letter struct {
	_       payload.Strict
	Kind    string  `json:"kind"`
	To      string  `json:"to"`
	ToName  *string `json:"to_name"`
	Subject string  `json:"subject"`
	Text    string  `json:"text"`
	HTML    *string `json:"html"`
	Purpose string  `json:"purpose,default"`
}

func (l *letter) Defaults() { l.Purpose = transactional }

type headerList []Pair

func (h *headerList) Accept(given any) error {
	items, isList := given.([]any)
	if !isList {
		return errors.New("headers must be a list of name and value pairs")
	}
	*h = make(headerList, len(items))
	for index, item := range items {
		pair, _ := item.([]any)
		if len(pair) != 2 {
			return errors.New("each header must be a name and a value")
		}
		for position, part := range pair {
			text, isText := part.(string)
			if !isText {
				return errors.New("each header must be a name and a value")
			}
			(*h)[index][position] = text
		}
	}
	return nil
}

type exchange struct {
	_              payload.Strict
	Kind           string     `json:"kind"`
	OnResponse     *string    `json:"on_response"`
	Context        any        `json:"context,default"`
	ClientIdentity *string    `json:"client_identity"`
	Authentication *string    `json:"authentication"`
	Method         string     `json:"method"`
	URL            string     `json:"url"`
	Headers        headerList `json:"headers,default"`
	Body           *string    `json:"body"`
}

func (e *exchange) Defaults() { e.Context, e.Headers = map[string]any{}, headerList{} }

var credentialHeaders = []string{"authorization", "proxy-authorization", "cookie", "x-api-key"}

var commands = map[string]func() command{
	"create": func() command { return &create{} }, "update": func() command { return &update{} },
	"delete": func() command { return &removal{} }, "archive": func() command { return &removal{} }, "restore": func() command { return &removal{} },
	"kv_set": func() command { return &keep{} }, "kv_delete": func() command { return &forget{} },
	"emit": func() command { return &emission{} }, "invoke": func() command { return &invocation{} },
	"notify": func() command { return &notice{} }, "email": func() command { return &letter{} }, "http": func() command { return &exchange{} },
}

func readCommand(written []byte) (command, error) {
	var named struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(written, &named); err != nil {
		return nil, fault.New(fault.Validation, codeEffectInvalid, err.Error())
	}
	build, known := commands[named.Kind]
	if !known {
		return nil, fault.Newf(fault.Validation, codeEffectInvalid, "unknown command kind %q", named.Kind)
	}
	wanted := build()
	if err := payload.DecodeValues(written, wanted, "effect"); err != nil {
		return nil, fault.New(fault.Validation, codeEffectInvalid, err.Error())
	}
	return wanted, nil
}

func checkDurable(ctx context.Context, kind string) error {
	entity, err := entityOf(ctx, kind)
	if err != nil {
		return err
	}
	if !records.Changeable(entity) {
		return fault.Newf(fault.Validation, codeEffectUnsupported, "%s does not declare single-transaction durable mutations", kind)
	}
	return nil
}

func (c *create) check(ctx context.Context, _ *catalog.Plugin) error {
	return checkDurable(ctx, c.RecordType)
}

func (u *update) check(ctx context.Context, _ *catalog.Plugin) error {
	return checkDurable(ctx, u.RecordType)
}

func (r *removal) check(ctx context.Context, _ *catalog.Plugin) error {
	return checkDurable(ctx, r.RecordType)
}

func (k *keep) check(context.Context, *catalog.Plugin) error { return checkKept(k.Collection, k.ID) }

func (f *forget) check(context.Context, *catalog.Plugin) error { return checkKept(f.Collection, f.ID) }

func checkKept(collection, id string) error {
	if checkItem(collection, &id) != nil {
		return fault.New(fault.Validation, codeEffectInvalid, "invalid key-value collection or id")
	}
	return nil
}

func (e *emission) check(_ context.Context, plugin *catalog.Plugin) error {
	if declaredEmit(plugin, e.Name) == nil {
		return fault.New(fault.Forbidden, codeEventUndeclared, "the emitted event must be declared")
	}
	return nil
}

func (n *notice) check(_ context.Context, plugin *catalog.Plugin) error {
	if !declaresNotification(plugin, n.Name) {
		return fault.New(fault.Forbidden, codeNoticeUndeclared, "the notification must be declared")
	}
	return nil
}

func (l *letter) check(_ context.Context, plugin *catalog.Plugin) error {
	if !plugin.Manifest.Allows(sendsEmail) {
		return fault.New(fault.Forbidden, "plugin_email_not_allowed", "declare emails.send in requires to send e-mail")
	}
	if _, valid := identity.ParseEmail(l.To); !valid {
		return fault.New(fault.Validation, "", "invalid email")
	}
	if l.Purpose != transactional && l.Purpose != "marketing" {
		return fault.New(fault.Validation, codeEffectInvalid, "purpose must be transactional or marketing")
	}
	subject := []rune(l.Subject)
	if strings.TrimSpace(l.Subject) == "" || strings.ContainsAny(l.Subject, "\r\n") || len(subject) > longestSubject ||
		len(l.Text) > largestLetter || l.HTML != nil && len(*l.HTML) > largestLetter {
		return fault.New(fault.Validation, codeEffectInvalid, "the subject must be one line of up to 200 characters and the bodies up to 100 KiB")
	}
	return nil
}

func (i *invocation) check(ctx context.Context, plugin *catalog.Plugin) error {
	found, err := operation(ctx, i.Operation)
	if err != nil {
		return err
	}
	if !plugin.Manifest.UsesOperation(i.Operation) || found == nil || !found.Spec.Durable {
		return fault.New(fault.Validation, codeEffectUnsupported, "the operation must declare durable execution support")
	}
	return nil
}

func (e *exchange) check(_ context.Context, plugin *catalog.Plugin) error {
	declared := plugin.Manifest
	if e.OnResponse != nil && (*e.OnResponse == "" || len(*e.OnResponse) > longestItem || !slices.Contains(declared.Events, *e.OnResponse)) {
		return invalid("on_response must be an event declared in the plugin manifest")
	}
	for _, header := range e.Headers {
		if slices.Contains(credentialHeaders, strings.ToLower(header[0])) {
			return invalid("deferred HTTP authentication headers must use a credential reference")
		}
	}
	address, err := url.Parse(e.URL)
	if err != nil {
		return invalid("the URL is invalid")
	}
	if e.Authentication != nil {
		if _, err := authenticationSetting(declared, *e.Authentication, address); err != nil {
			return err
		}
	}
	if e.ClientIdentity != nil {
		if _, err := identitySetting(declared, *e.ClientIdentity, address); err != nil {
			return err
		}
	}
	if !slices.Contains(outbound.Methods, e.Method) {
		return fault.New(fault.Validation, codeEffectInvalid, "the HTTP method must be GET, POST, PUT, PATCH or DELETE")
	}
	host := strings.ToLower(address.Hostname())
	if host == "" || address.Scheme != "https" && address.Scheme != "http" {
		return fault.New(fault.Validation, codeEffectInvalid, "the URL is invalid")
	}
	if !declared.HostAllowed(host) {
		return fault.Newf(fault.Forbidden, codeHostNotAllowed, "%s is not in [http] allowed_hosts", host)
	}
	return nil
}

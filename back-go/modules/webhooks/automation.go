package webhooks

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/notifications"
	contract "aphel/contracts/webhooks"
	"aphel/fault"
	"aphel/fields"
	"aphel/modules/webhooks/incoming"
	"aphel/outbound"
	"aphel/payload"
	"aphel/record"
	"aphel/secrets"
)

const (
	webhookOption  = "incoming_webhook_id"
	webhookPath    = "trigger." + webhookOption
	reservedPrefix = "x-aphel-"
	mostHeaders    = 20
	largestBody    = 64 * 1024
	shortestSecret = 16
	signing        = "signing_secret"
	jsonContent    = "application/json"
	headerSymbols  = "!#$%&'*+-.^_`|~"
)

func object(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

var trigger = &automation.Trigger{
	Key: automation.IncomingWebhook, Label: "Webhook de entrada",
	Description: "An incoming webhook created or updated a record of the automation type; `incoming_webhook_id` is required and `trigger.payload.body` carries the received body (up to 16 KB)",
	Options:     object(map[string]any{webhookOption: map[string]any{"type": "string", "format": "uuid"}}, webhookOption),
	Supports:    automation.Automatable,
	Listens:     func(event string) bool { return event == incoming.EventProcessed },
	Candidates: func(_ context.Context, event *change.Event) ([]automation.Candidate, error) {
		if event.Record == nil {
			return nil, nil
		}
		return automation.Single(automation.IncomingWebhook, event, *event.Record), nil
	},
	Accepts: func(spec *automation.TriggerSpec, candidate *automation.Candidate) bool {
		expected := spec.Text(webhookOption)
		return expected != "" && notifications.PayloadText(candidate.Moment.Payload, webhookOption) == expected
	},
	Check: func(spec *automation.TriggerSpec, _ *fields.Set) (problems fault.Problems) {
		if spec.Text(webhookOption) == "" {
			problems.Check(webhookPath, "is required")
		}
		return problems
	},
	References: func(spec *automation.TriggerSpec) []automation.SpecReference {
		if id := spec.Text(webhookOption); id != "" {
			return []automation.SpecReference{{Path: webhookPath, Kind: contract.Incoming, ID: id}}
		}
		return nil
	},
}

var call = &automation.Action{
	Key: automation.CallWebhook, Label: "Chamar webhook",
	Description: "Calls an external URL (same SSRF protection as outgoing webhooks) with `method` (POST by default; GET and DELETE send no body), extra `headers` (the `X-Aphel-*`, `Content-Type` and `User-Agent` headers are reserved) and `content_type` (application/json by default); `signing_secret` is write-only, kept in the secret vault and used to sign `X-Aphel-Signature`; set `retry_safe` when the receiver is idempotent",
	Config: object(map[string]any{
		"url":                       map[string]any{"type": "string", "format": "uri"},
		"method":                    map[string]any{"type": "string", "enum": []string{"GET", "POST", "PUT", "PATCH", "DELETE"}, "default": "POST"},
		"headers":                   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "maxProperties": mostHeaders},
		"content_type":              map[string]any{"type": "string", "default": jsonContent},
		"body":                      map[string]any{"description": "JSON object or text with templates; defaults to the record and run ids plus the record"},
		signing:                     map[string]any{"type": "string", "writeOnly": true, "minLength": shortestSecret},
		"signing_secret_configured": map[string]any{"type": "boolean", "readOnly": true},
		"retry_safe":                map[string]any{"type": "boolean", "default": false},
	}, "url"),
	Secrets:  []string{signing},
	Supports: automation.Automatable,
	Permissions: func(*record.Entity, map[string]any) []access.Permission {
		return []access.Permission{access.SettingsManage}
	},
	RetrySafe: func(config map[string]any) bool { return config["retry_safe"] == true },
	Check:     checkCall,
	Execute:   execute,
}

func checkCall(_ context.Context, validation *automation.Validation, config map[string]any) error {
	validation.OnlyKeys(config, "url", "method", "headers", "content_type", "body", signing, "signing_secret_configured", "retry_safe")
	switch url := automation.Text(config, "url"); {
	case url == "":
		validation.Problem("url", "is required")
	case !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://"):
		validation.Problem("url", "must be an http(s) URL")
	case strings.Contains(url, "{{"):
		validation.Problem("url", "cannot use templates")
	}
	if method, given := config["method"]; given {
		if written, _ := method.(string); !slices.Contains(outbound.Methods, written) {
			validation.Problem("method", "must be GET, POST, PUT, PATCH or DELETE")
		}
	}
	checkHeaders(validation, config["headers"])
	if kind, given := config["content_type"]; given {
		if written, _ := kind.(string); strings.TrimSpace(written) == "" || strings.ContainsAny(written, "\r\n") {
			validation.Problem("content_type", "must be a media type such as application/json")
		}
	}
	if safe, given := config["retry_safe"]; given {
		if _, known := safe.(bool); !known {
			validation.Problem("retry_safe", "must be true or false")
		}
	}
	if secret, written := config[signing].(string); written && len(strings.TrimSpace(secret)) < shortestSecret {
		validation.Problem(signing, "must have at least 16 characters")
	}
	return nil
}

func validHeader(name string) bool {
	return name != "" && !strings.ContainsFunc(name, func(letter rune) bool {
		digit, alphabetic := letter >= '0' && letter <= '9', letter >= 'a' && letter <= 'z' || letter >= 'A' && letter <= 'Z'
		return !digit && !alphabetic && !strings.ContainsRune(headerSymbols, letter)
	})
}

func ownHeader(name string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), reservedPrefix)
}

func checkHeaders(validation *automation.Validation, written any) {
	if written == nil {
		return
	}
	headers, known := written.(map[string]any)
	if !known {
		validation.Problem("headers", "must be an object of text values")
		return
	}
	if len(headers) > mostHeaders {
		validation.Problem("headers", fmt.Sprintf("can have at most %d headers", mostHeaders))
	}
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		_, text := headers[name].(string)
		switch {
		case !validHeader(name):
			validation.Problem("headers", name+" is not a valid header name")
		case outbound.Reserved(name) || ownHeader(name):
			validation.Problem("headers", name+" is reserved")
		case !text:
			validation.Problem("headers", name+" must be text")
		}
	}
}

func bodyOf(step *automation.Step, config map[string]any) (string, error) {
	content := config["body"]
	if content == nil {
		content = map[string]any{
			"automation_id": step.AutomationID, "run_id": step.RunID, "record_type": step.Record.Type, "record_id": step.Record.ID, "record": step.Data,
		}
	}
	body, isText := content.(string)
	if !isText {
		written, err := payload.Encode(content)
		if err != nil {
			return "", err
		}
		body = string(written)
	}
	if len(body) > largestBody {
		return "", fault.Newf(fault.Validation, "", "the webhook body can have at most %d bytes", largestBody)
	}
	return body, nil
}

func execute(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
	url := automation.Text(config, "url")
	if url == "" {
		return nil, fault.New(fault.Validation, "", "url is required")
	}
	secret, err := secrets.Reveal(ctx, step.SecretKey(signing))
	if err != nil {
		return nil, err
	}
	body, err := bodyOf(step, config)
	if err != nil {
		return nil, err
	}
	policy, err := outbound.Current(ctx)
	if err != nil {
		return nil, err
	}
	var refused *outbound.Rejection
	if err := policy.Check(ctx, url); errors.As(err, &refused) {
		return nil, fault.New(fault.Validation, "", "the webhook URL was refused: "+refused.Message)
	} else if err != nil {
		return nil, err
	}
	sent := outbound.Request{URL: url, Method: automation.Text(config, "method"), ContentType: automation.Text(config, "content_type"), Body: body}
	if !slices.Contains(outbound.Methods, sent.Method) {
		sent.Method = "POST"
	}
	extra, _ := config["headers"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(extra)) {
		if value, isText := extra[name].(string); isText && !ownHeader(name) {
			sent.Headers = append(sent.Headers, outbound.Header{Name: name, Value: value})
		}
	}
	delivery, key := clock.NewID(), ""
	if secret != nil {
		key = *secret
	}
	sent.Headers = append(sent.Headers, contract.Headers(delivery, automation.EventWebhook, key, body)...)
	reply := policy.Send(ctx, sent)
	switch {
	case reply.Succeeded():
		return map[string]any{"delivery_id": delivery, "status": reply.Status, "duration_ms": reply.Duration.Milliseconds()}, nil
	case reply.Error != nil:
		return nil, fault.New(fault.Persistence, "", "webhook call failed: "+*reply.Error)
	}
	return nil, fault.Newf(fault.Persistence, "", "webhook answered HTTP %d", *reply.Status)
}

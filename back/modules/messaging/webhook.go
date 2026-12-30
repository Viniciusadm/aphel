package messaging

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/limit"
)

var webhookCalls = limit.Limiter{Scope: "messaging.webhook", Limit: 600, Window: time.Minute}

func unknownWebhook() error {
	return fault.New(fault.NotFound, codeWebhookUnknown, "unknown webhook")
}

func rejectedWebhook(err error) error {
	var problem *messaging.Failure
	switch {
	case !errors.As(err, &problem):
		return err
	case problem.Code == messaging.CodeWebhookUnsupported:
		return unknownWebhook()
	case problem.Permanent:
		return fault.New(fault.Unauthorized, codeWebhookRejected, problem.Message)
	}
	return fault.New(fault.Unavailable, codeWebhookFailed, problem.Message)
}

func webhookTarget(ctx context.Context, written string) (*channel, *messaging.Connection, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, nil, unknownWebhook()
	}
	if err := webhookCalls.Check(ctx, id, "too many webhook calls, wait a minute"); err != nil {
		return nil, nil, err
	}
	found, err := findChannel(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if found == nil || !found.active || found.enabled == nil || found.enabled.Source != "" {
		return nil, nil, unknownWebhook()
	}
	connection, err := found.connection(ctx)
	return found, connection, err
}

func verifyWebhook(w http.ResponseWriter, r *http.Request) error {
	ctx := access.With(r.Context(), access.System())
	found, connection, err := webhookTarget(ctx, r.PathValue("channel_id"))
	if err != nil {
		return err
	}
	if found.enabled.VerifyWebhook == nil {
		return unknownWebhook()
	}
	given := map[string]string{}
	for key, values := range r.URL.Query() {
		given[key] = values[len(values)-1]
	}
	challenge, err := found.enabled.VerifyWebhook(connection, given)
	if err != nil {
		return rejectedWebhook(err)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, err = io.WriteString(w, challenge)
	return err
}

func receiveWebhook(w http.ResponseWriter, r *http.Request) error {
	ctx := access.With(r.Context(), access.System())
	found, connection, err := webhookTarget(ctx, r.PathValue("channel_id"))
	if err != nil {
		return err
	}
	if found.enabled.ReadWebhook == nil {
		return unknownWebhook()
	}
	body, err := httpapi.ReadAll(w, r, httpapi.LargestBody)
	if err != nil {
		return err
	}
	headers := map[string]string{}
	for name, values := range r.Header {
		headers[strings.ToLower(name)] = values[len(values)-1]
	}
	batch, err := found.enabled.ReadWebhook(connection, headers, body)
	if err != nil {
		return rejectedWebhook(err)
	}
	result, err := found.accept(ctx, batch)
	if err != nil {
		return err
	}
	return httpapi.JSON(w, http.StatusOK, result)
}

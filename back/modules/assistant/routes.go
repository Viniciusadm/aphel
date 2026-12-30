package assistant

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/jobs"
)

const (
	codeLife     = 15 * time.Minute
	secretHeader = "X-Telegram-Bot-Api-Secret-Token"

	codeNoBot    = "assistant_bot_missing"
	codeNoLink   = "assistant_link_not_found"
	codeRejected = "assistant_webhook_rejected"
)

type personalAnswer struct {
	Bot  *string `json:"bot_username"`
	Link *link   `json:"link"`
}

type codeAnswer struct {
	Code      string       `json:"code"`
	Command   string       `json:"command"`
	ExpiresAt clock.Moment `json:"expires_at"`
	StartLink string       `json:"start_link"`
}

type settingsAnswer struct {
	Telegram *connectedBot `json:"telegram"`
}

func routes(r *httpapi.Group) {
	r.Get("/assistant/me", allowed(use, http.StatusOK, personal))
	r.Post("/assistant/me/codes", allowed(use, http.StatusCreated, createCode))
	r.Delete("/assistant/me/links/{link_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, unlink(r.Context(), r.PathValue("link_id")))
	})
	r.Get("/assistant/settings", allowed(manage, http.StatusOK, settings))
	r.Put("/assistant/settings/telegram", answerConnected)
	r.Delete("/assistant/settings/telegram", func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), manage); err != nil {
			return err
		}
		return httpapi.Done(w, disconnect(r.Context()))
	})
	r.Open(http.MethodPost, webhook, receive)
}

func allowed[T any](permission access.Permission, status int, answer func(context.Context) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), permission); err != nil {
			return err
		}
		return httpapi.Respond(w, status)(answer(r.Context()))
	}
}

func personal(ctx context.Context) (*personalAnswer, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	bot, err := storedBot(ctx)
	if err != nil {
		return nil, err
	}
	answer := &personalAnswer{}
	if bot != nil {
		answer.Bot = &bot.Username
	}
	answer.Link, err = linkOfUser(ctx, scope.UserID)
	return answer, err
}

func createCode(ctx context.Context) (*codeAnswer, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	bot, err := storedBot(ctx)
	if err != nil {
		return nil, err
	}
	if bot == nil {
		return nil, fault.New(fault.NotFound, codeNoBot, "no Telegram bot is connected to the assistant yet")
	}
	code, expires := newCode(), clock.Now().Add(codeLife)
	return &codeAnswer{
		Code: code, Command: "/start " + code, ExpiresAt: clock.Moment{Time: expires},
		StartLink: "https://t.me/" + strings.TrimLeft(strings.TrimSpace(bot.Username), "@") + "?start=" + code,
	}, saveCode(ctx, hashOf(code), scope.UserID, expires)
}

func unlink(ctx context.Context, written string) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	id, valid := clock.ParseID(written)
	deleted := false
	if valid {
		if deleted, err = deleteLink(ctx, id, scope.UserID); err != nil {
			return err
		}
	}
	if !deleted {
		return fault.New(fault.NotFound, codeNoLink, "link not found")
	}
	return nil
}

func settings(ctx context.Context) (*settingsAnswer, error) {
	bot, err := storedBot(ctx)
	return &settingsAnswer{bot}, err
}

func answerConnected(w http.ResponseWriter, r *http.Request) error {
	input, err := httpapi.Body[struct {
		Token string `json:"token"`
	}](w, r)
	if err != nil {
		return err
	}
	return allowed(manage, http.StatusOK, func(ctx context.Context) (*settingsAnswer, error) {
		bot, err := connect(ctx, input.Token)
		return &settingsAnswer{bot}, err
	})(w, r)
}

func receive(w http.ResponseWriter, r *http.Request) error {
	received, err := httpapi.Body[any](w, r)
	if err != nil {
		return err
	}
	if err := webhookCalls.Check(r.Context(), "telegram", "too many webhook calls, wait a minute"); err != nil {
		return err
	}
	ctx := access.With(r.Context(), access.System())
	known, err := acceptsWebhook(ctx, r.Header.Get(secretHeader))
	if err != nil {
		return err
	}
	if !known {
		return fault.New(fault.Unauthorized, codeRejected, "unknown webhook")
	}
	job := jobs.Job{Kind: updateJob, Payload: received, MaxAttempts: 1}
	if number, given := mapIn(received)["update_id"].(int64); given {
		job.UniqueKey = updateJob + ":" + asText(number)
	}
	if _, err := jobs.EnqueueNow(ctx, job); err != nil {
		return err
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

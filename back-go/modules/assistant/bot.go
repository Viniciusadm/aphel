package assistant

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"strings"
	"unicode"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
	"aphel/secrets"
	"aphel/tenant"
)

const codeToken = "assistant_telegram_token_invalid"

func connectedToken(ctx context.Context) (*string, error) {
	bot, err := storedBot(ctx)
	if err != nil || bot == nil {
		return nil, err
	}
	return secrets.Reveal(ctx, module.SecretKey(key, tokenKey))
}

func acceptsWebhook(ctx context.Context, sent string) (bool, error) {
	if sent == "" {
		return false, nil
	}
	secret, err := secrets.Reveal(ctx, module.SecretKey(key, webhookKey))
	if err != nil || secret == nil {
		return false, err
	}
	given, expected := sha256.Sum256([]byte(sent)), sha256.Sum256([]byte(*secret))
	return subtle.ConstantTimeCompare(given[:], expected[:]) == 1, nil
}

func connect(ctx context.Context, written string) (*connectedBot, error) {
	token := strings.TrimSpace(written)
	if !strings.Contains(token, ":") || strings.ContainsFunc(token, unicode.IsSpace) {
		return nil, fault.New(fault.Validation, codeToken, "paste the token @BotFather showed when the bot was created")
	}
	service := telegram{telegramAddress, token}
	bot, err := service.me(ctx)
	if err != nil {
		return nil, fault.New(fault.Validation, codeToken, "Telegram refused the token: "+fault.From(err).Error())
	}
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	secret := strings.ReplaceAll(clock.NewID(), "-", "")
	if err := service.setWebhook(ctx, strings.TrimRight(settings.BaseURL(), "/")+"/api/v1"+webhook, secret); err != nil {
		return nil, err
	}
	bot.ConnectedAt = clock.Moment{Time: clock.Now()}
	return bot, keepBot(ctx, bot, token, secret)
}

func keepBot(ctx context.Context, bot *connectedBot, token, secret string) error {
	previous, err := storedBot(ctx)
	if err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveBot(ctx, tx, bot, scope.UserID); err != nil {
			return err
		}
		if err := announce(ctx, tx, "assistant.telegram_connected", bot.Username, usernameOf(previous), bot.Username, change.Redacted(tokenKey)); err != nil {
			return err
		}
		if err := secrets.Store(ctx, tx, module.SecretKey(key, tokenKey), token); err != nil {
			return err
		}
		return secrets.Store(ctx, tx, module.SecretKey(key, webhookKey), secret)
	})
}

func usernameOf(bot *connectedBot) any {
	if bot == nil {
		return nil
	}
	return bot.Username
}

func announce(ctx context.Context, tx *database.Tx, event, username string, old, current any, others ...change.Field) error {
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: botKind, ID: botRecord}, Type: event, Payload: map[string]any{"username": username},
		Changes: append([]change.Field{{Field: "username", Old: old, New: current}}, others...),
	})
}

func disconnect(ctx context.Context) error {
	token, err := connectedToken(ctx)
	if err != nil {
		return err
	}
	if token != nil {
		if _, err := (telegram{telegramAddress, *token}).call(ctx, "deleteWebhook", map[string]any{}); err != nil {
			slog.WarnContext(ctx, "assistant could not remove the Telegram webhook", "error", err)
		}
	}
	previous, err := storedBot(ctx)
	if err != nil || previous == nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := deleteBot(ctx, tx); err != nil {
			return err
		}
		if err := announce(ctx, tx, "assistant.telegram_disconnected", previous.Username, previous.Username, nil); err != nil {
			return err
		}
		if err := secrets.Remove(ctx, tx, module.SecretKey(key, tokenKey)); err != nil {
			return err
		}
		return secrets.Remove(ctx, tx, module.SecretKey(key, webhookKey))
	})
}

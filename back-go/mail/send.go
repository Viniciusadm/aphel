package mail

import (
	"cmp"
	"context"
	"log/slog"

	"aphel/config"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
	"aphel/secrets"
)

const (
	CodeNotConfigured  = "mail_not_configured"
	CodeDeliveryFailed = "mail_delivery_failed"

	defaultPort = 587
)

var PasswordKey = secrets.Organization("smtp_password")

type Transport interface {
	Deliver(ctx context.Context, message Message) error
}

type TransportSource interface {
	Transport(ctx context.Context) (Transport, error)
}

type RecipientPolicy interface {
	CheckRecipient(ctx context.Context, address, purpose string) error
}

func CheckRecipient(ctx context.Context, address, purpose string) error {
	policies, err := module.Extensions[RecipientPolicy](ctx)
	if err != nil {
		return err
	}
	for _, policy := range policies {
		if err := policy.CheckRecipient(ctx, address, purpose); err != nil {
			return err
		}
	}
	return nil
}

func Send(ctx context.Context, message Message) error {
	transport, err := current(ctx)
	if err != nil {
		return err
	}
	if transport == nil {
		return fault.New(fault.Validation, CodeNotConfigured, "no outgoing mail transport is configured")
	}
	return transport.Deliver(ctx, message)
}

func Configured(ctx context.Context) (bool, error) {
	transport, err := current(ctx)
	return transport != nil, err
}

func current(ctx context.Context) (Transport, error) {
	sources, err := module.Extensions[TransportSource](ctx)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		if transport, err := source.Transport(ctx); err != nil || transport != nil {
			return transport, err
		}
	}
	server, err := configured(ctx)
	if err != nil || server == nil {
		return nil, err
	}
	return *server, nil
}

func configured(ctx context.Context) (*Server, error) {
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return nil, err
	}
	fallback := config.MailFromEnvironment()
	server := &Server{
		Host: fallback.Host, Port: cmp.Or(fallback.Port, defaultPort), Security: fallback.Security, Username: fallback.Username, Password: fallback.Password, From: fallback.From,
	}
	if stored := settings.Mail; stored.Host != nil && *stored.Host != "" {
		server.Host, server.Security = *stored.Host, stored.Security
		server.Port = cmp.Or(int(stored.Port), server.Port)
		server.From = written(stored.From, fallback.From)
		server.Username = written(stored.Username, fallback.Username)
	}
	if server.Host == "" || server.From == "" {
		return nil, nil
	}
	if server.Security != SecurityNone && server.Security != SecurityTLS {
		server.Security = SecurityStartTLS
	}
	password, err := secrets.Reveal(ctx, PasswordKey)
	server.Password = written(password, fallback.Password)
	return server, err
}

func written(value *string, otherwise string) string {
	if value == nil {
		return otherwise
	}
	return *value
}

type Delivery struct {
	Sent bool
	Link *string
	Err  error
}

func Offer(ctx context.Context, message Message, link string) Delivery {
	err := Send(ctx, message)
	if err == nil {
		return Delivery{Sent: true}
	}
	slog.WarnContext(ctx, "could not send an e-mail", "subject", message.Subject, "error", err)
	if fault.Is(err, CodeNotConfigured) {
		return Delivery{Link: &link}
	}
	return Delivery{Err: err}
}

func (d Delivery) Failure() error {
	if d.Err == nil {
		return nil
	}
	return fault.Newf(fault.Unavailable, CodeDeliveryFailed, "the mail server refused the message: %v", d.Err)
}

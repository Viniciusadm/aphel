package mail

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"slices"
	"strconv"
	"time"

	"aphel/clock"
	"aphel/fault"
)

const (
	smtpTimeout = time.Minute

	SecurityNone     = "none"
	SecurityStartTLS = "starttls"
	SecurityTLS      = "tls"
)

type Server struct {
	Host     string
	Port     int
	Security string
	Username string
	Password string
	From     string
	Address  string
}

func (s Server) Deliver(ctx context.Context, message Message) error {
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return fault.Newf(fault.Configuration, "", "invalid sender address: %v", err)
	}
	to, err := mail.ParseAddress(message.To)
	if err != nil {
		return fault.Newf(fault.Validation, "", "invalid recipient: %v", err)
	}
	return describe(s.Submit(ctx, from.Address, []string{to.Address}, message.encode(from, to, clock.Now())))
}

func (s Server) Submit(ctx context.Context, from string, to []string, content []byte) error {
	return s.converse(ctx, func(client *smtp.Client) error {
		if err := client.Mail(from); err != nil {
			return err
		}
		for _, recipient := range to {
			if err := client.Rcpt(recipient); err != nil {
				return err
			}
		}
		data, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := data.Write(content); err != nil {
			return err
		}
		return data.Close()
	})
}

func (s Server) Test(ctx context.Context) error { return describe(s.Reach(ctx)) }

func (s Server) Reach(ctx context.Context) error {
	return s.converse(ctx, func(client *smtp.Client) error { return client.Noop() })
}

func (s Server) converse(ctx context.Context, talk func(*smtp.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, smtpTimeout)
	defer cancel()
	client, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := talk(client); err != nil {
		return err
	}
	client.Quit()
	return nil
}

func (s Server) connect(ctx context.Context) (*smtp.Client, error) {
	connection, err := new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort(cmp.Or(s.Address, s.Host), strconv.Itoa(s.Port)))
	if err != nil {
		return nil, err
	}
	if deadline, limited := ctx.Deadline(); limited {
		connection.SetDeadline(deadline)
	}
	client, err := s.greet(ctx, connection)
	if err != nil {
		connection.Close()
	}
	return client, err
}

func (s Server) greet(ctx context.Context, connection net.Conn) (*smtp.Client, error) {
	encryption := &tls.Config{ServerName: s.Host}
	if s.Security == SecurityTLS {
		secured := tls.Client(connection, encryption)
		if err := secured.HandshakeContext(ctx); err != nil {
			return nil, &tlsError{err}
		}
		connection = secured
	}
	client, err := smtp.NewClient(connection, s.Host)
	if err != nil {
		return nil, err
	}
	if name, err := os.Hostname(); err == nil {
		if err := client.Hello(name); err != nil {
			return nil, err
		}
	}
	if s.Security == SecurityStartTLS {
		if err := client.StartTLS(encryption); err != nil {
			return nil, &tlsError{err}
		}
	}
	if s.Username == "" || s.Password == "" {
		return client, nil
	}
	return client, client.Auth(&credentials{username: s.Username, password: s.Password})
}

type credentials struct {
	username string
	password string
	answers  []string
}

func (c *credentials) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if slices.Contains(server.Auth, "PLAIN") {
		return "PLAIN", []byte("\x00" + c.username + "\x00" + c.password), nil
	}
	c.answers = []string{c.username, c.password}
	return "LOGIN", nil, nil
}

func (c *credentials) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if len(c.answers) == 0 {
		return nil, errors.New("the server asked for more credentials than expected")
	}
	answer := c.answers[0]
	c.answers = c.answers[1:]
	return []byte(answer), nil
}

type tlsError struct{ cause error }

func (e *tlsError) Error() string { return e.cause.Error() }

func (e *tlsError) Unwrap() error { return e.cause }

func refusal(answer *textproto.Error) string {
	duration := "permanent"
	if answer.Code < 500 {
		duration = "transient"
	}
	return fmt.Sprintf("%s error (%d): %s", duration, answer.Code, answer.Msg)
}

func describe(err error) error {
	if err == nil {
		return nil
	}
	var refused *textproto.Error
	var network net.Error
	var secure *tlsError
	reason := "could not connect to the SMTP server: check the host and the port"
	switch {
	case errors.As(err, &refused) && slices.Contains([]int{530, 534, 535}, refused.Code):
		reason = "authentication failed: the SMTP server rejected the username or password"
	case errors.As(err, &network) && network.Timeout():
		reason = "the connection to the SMTP server timed out: check the host, the port and the firewall"
	case errors.As(err, &secure):
		reason = "TLS negotiation failed: check the security mode (none, starttls or tls) for this port"
	case errors.As(err, &refused):
		return fault.New(fault.Internal, "", "the SMTP server refused the request: "+refusal(refused))
	}
	return fault.Newf(fault.Internal, "", "%s (%v)", reason, err)
}

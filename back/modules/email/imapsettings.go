package email

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/mail"
)

const (
	passwordKey     = "password"
	smtpPasswordKey = "smtp_password"
)

type accountSettings struct {
	Address      string `json:"address"`
	Username     string `json:"username"`
	SMTPUsername string `json:"smtp_username,omitempty"`
	IMAPHost     string `json:"imap_host"`
	IMAPPort     int    `json:"imap_port"`
	IMAPSecurity string `json:"imap_security"`
	SMTPHost     string `json:"smtp_host"`
	SMTPPort     int    `json:"smtp_port"`
	SMTPSecurity string `json:"smtp_security"`
	SentFolder   string `json:"sent_folder,omitempty"`
}

func validPort(written any) (port int, valid bool) {
	var number float64
	switch written := written.(type) {
	case json.Number:
		number, _ = written.Float64()
	case float64:
		number = written
	case int:
		number = float64(written)
	case int64:
		number = float64(written)
	case string:
		parsed, err := strconv.ParseUint(strings.TrimSpace(written), 10, 16)
		return int(parsed), err == nil && parsed > 0
	}
	return int(number), number >= 1 && number <= math.MaxUint16 && number == math.Trunc(number)
}

type settingsReader struct {
	written mailboxes.Settings
	problem string
}

func (r *settingsReader) fail(format string, arguments ...any) {
	r.problem = cmp.Or(r.problem, fmt.Sprintf(format, arguments...))
}

func (r *settingsReader) security(key string) string {
	switch written := strings.ToLower(r.written.Text(key)); written {
	case "", "ssl":
		return mail.SecurityTLS
	case mail.SecurityTLS, mail.SecurityStartTLS, mail.SecurityNone:
		return written
	}
	r.fail("%s must be tls, starttls or none", key)
	return ""
}

func (r *settingsReader) host(key string) string {
	host := strings.ToLower(r.written.Text(key))
	switch {
	case host == "":
		r.fail("%s is required", key)
	case len(host) > longestDomain || strings.ContainsAny(host[:1], ".-") || strings.ContainsFunc(host, func(letter rune) bool { return letter != ':' && notInDomain(letter) }):
		r.fail("%s must be a host name", key)
	}
	return host
}

func (r *settingsReader) port(key string, usual int) int {
	written := r.written[key]
	if written == nil {
		return usual
	}
	port, valid := validPort(written)
	if !valid {
		r.fail("%s must be a port between 1 and 65535", key)
	}
	return port
}

func usualPort(security string, encrypted, upgraded, plain int) int {
	switch security {
	case mail.SecurityTLS:
		return encrypted
	case mail.SecurityStartTLS:
		return upgraded
	}
	return plain
}

func readAccount(written mailboxes.Settings) (*accountSettings, error) {
	reader := &settingsReader{written: written}
	read := &accountSettings{IMAPSecurity: reader.security("imap_security"), SMTPSecurity: reader.security("smtp_security"), Username: written.Text("username")}
	if read.Username == "" {
		reader.fail("username is required")
	}
	address := written.Text("address")
	if address == "" && strings.Contains(read.Username, "@") {
		address = read.Username
	}
	if address == "" {
		reader.fail("address is required when the username is not an e-mail address")
	}
	address, problem := contract.NormalizeAddress(address)
	if problem != "" {
		reader.fail("address %s", problem)
	}
	read.Address, read.SMTPUsername, read.SentFolder = address, cmp.Or(written.Text("smtp_username"), read.Username), written.Text("sent_folder")
	read.IMAPHost = reader.host("imap_host")
	read.IMAPPort = reader.port("imap_port", usualPort(read.IMAPSecurity, 993, 143, 143))
	read.SMTPHost = reader.host("smtp_host")
	read.SMTPPort = reader.port("smtp_port", usualPort(read.SMTPSecurity, 465, 587, 25))
	if reader.problem != "" {
		return nil, mailboxes.Fail(mailboxes.Rejected, "%s", reader.problem)
	}
	return read, nil
}

func (s *accountSettings) stored() mailboxes.Settings {
	written := mailboxes.Settings{
		"address": s.Address, "username": s.Username, "imap_host": s.IMAPHost, "imap_port": s.IMAPPort, "imap_security": s.IMAPSecurity,
		"smtp_host": s.SMTPHost, "smtp_port": s.SMTPPort, "smtp_security": s.SMTPSecurity,
	}
	if s.SMTPUsername != s.Username {
		written["smtp_username"] = s.SMTPUsername
	}
	if s.SentFolder != "" {
		written["sent_folder"] = s.SentFolder
	}
	return written
}

var selfSavingHosts = []string{"smtp.gmail.com", "smtp.googlemail.com", "smtp.office365.com", "smtp-mail.outlook.com"}

func (s *accountSettings) savesSent() bool { return slices.Contains(selfSavingHosts, s.SMTPHost) }

type passwords struct{ imap, smtp string }

func readPasswords(credentials mailboxes.Credentials) (*passwords, error) {
	imap := credentials.Text(passwordKey)
	if imap == "" {
		return nil, mailboxes.Fail(mailboxes.Authentication, "the mailbox password is missing")
	}
	return &passwords{imap, cmp.Or(credentials.Text(smtpPasswordKey), imap)}, nil
}

func keptPasswords(credentials mailboxes.Credentials) mailboxes.Credentials {
	kept := mailboxes.Credentials{}
	for _, key := range []string{passwordKey, smtpPasswordKey} {
		if value := credentials.Text(key); value != "" {
			kept[key] = value
		}
	}
	return kept
}

package email

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/clock"
	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/contracts/messaging"
	"aphel/contracts/party"
	"aphel/fault"
	"aphel/mail"
	"aphel/mailtext"
	"aphel/payload"
)

const (
	imapSecret = "imap_password"
	smtpSecret = "smtp_password"

	longestChat = 100_000

	codeChannelInvalid = "messaging_channel_invalid"
	codeUnreachable    = "messaging_provider_unreachable"
	codeMediaMissing   = "messaging_media_not_found"
)

//go:embed locales/messaging-email.json
var channelDefinition []byte

func newChannel() *messaging.Channel {
	channel := &messaging.Channel{
		ContactKind: party.Email, References: true, Limits: &messaging.Limits{MaxBody: longestChat, Media: true},
		Check: checkChannel, Address: func(config map[string]any) string { return mailboxes.Settings(config).Text("address") },
		Test: testChannel, Send: sendChannel, Fetch: fetchChannel, FetchMedia: fetchChannelMedia,
	}
	if err := json.Unmarshal(channelDefinition, &channel.Definition); err != nil {
		panic(err)
	}
	return channel
}

func portOf(config map[string]any, key string, usual int) (int, bool) {
	if config[key] == nil {
		return usual, true
	}
	return validPort(config[key])
}

func validHost(host string) bool {
	return host != "" && len(host) <= longestDomain && !strings.ContainsAny(host[:1], ".-") && !strings.ContainsFunc(host, notInDomain)
}

func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func checkChannel(written map[string]any) (map[string]any, fault.Problems) {
	config, problems := mailboxes.Settings(written), fault.Problems{}
	address := mailtext.Email(config.Text("address"))
	if address == "" {
		problems.Check("config.address", "informe o endereço de e-mail da caixa")
	}
	normalized := map[string]any{"address": nullable(address), "display_name": nullable(mailtext.SingleLine(config.Text("display_name"), 120))}
	for _, key := range []string{"imap_host", "smtp_host"} {
		host := strings.ToLower(config.Text(key))
		if !validHost(host) {
			problems.Check("config."+key, "informe o nome do servidor, ex.: imap.exemplo.com")
		}
		normalized[key] = nullable(host)
	}
	for _, known := range []struct {
		key   string
		usual int
	}{{"imap_port", 993}, {"smtp_port", 465}} {
		port, valid := portOf(written, known.key, known.usual)
		if normalized[known.key] = port; !valid {
			normalized[known.key] = nil
			problems.Check("config."+known.key, "porta inválida")
		}
	}
	security := cmp.Or(config.Text("smtp_security"), mail.SecurityTLS)
	if security != mail.SecurityTLS && security != mail.SecurityStartTLS {
		problems.Check("config.smtp_security", "use tls (porta 465) ou starttls (porta 587)")
	}
	normalized["smtp_security"] = security
	normalized["imap_username"] = nullable(mailtext.Truncate(cmp.Or(config.Text("imap_username"), address), contract.LongestAddress))
	normalized["smtp_username"] = nullable(mailtext.Truncate(config.Text("smtp_username"), contract.LongestAddress))
	return normalized, problems
}

type channelAccount struct {
	*mailboxes.Account
	name *string
}

func accountOfChannel(connection *messaging.Connection) (*channelAccount, error) {
	config := mailboxes.Settings(connection.Config)
	incomplete := messaging.Refused(codeChannelInvalid, "the e-mail channel configuration is incomplete")
	username, address := config.Text("imap_username"), mailtext.Email(config.Text("address"))
	if username == "" || address == "" {
		return nil, incomplete
	}
	settings := mailboxes.Settings{
		"address": address, "username": username, "smtp_username": cmp.Or(config.Text("smtp_username"), username),
		"imap_security": mail.SecurityTLS, "smtp_security": mail.SecurityTLS,
	}
	if config.Text("smtp_security") == mail.SecurityStartTLS {
		settings["smtp_security"] = mail.SecurityStartTLS
	}
	for server, usual := range map[string]int{"imap": 993, "smtp": 465} {
		port, valid := portOf(connection.Config, server+"_port", usual)
		host := config.Text(server + "_host")
		if !valid || host == "" {
			return nil, incomplete
		}
		settings[server+"_host"], settings[server+"_port"] = host, port
	}
	password, err := connection.Credentials.Require(imapSecret)
	if err != nil {
		return nil, err
	}
	credentials := mailboxes.Credentials{passwordKey: password}
	if sending := connection.Credentials[smtpSecret]; sending != "" {
		credentials[smtpPasswordKey] = sending
	}
	return &channelAccount{&mailboxes.Account{Address: address, Settings: settings, Credentials: credentials}, optional(config.Text("display_name"))}, nil
}

func failureCode(refused *mailboxes.Failure) string {
	has := func(mark string) bool { return strings.Contains(refused.Message, mark) }
	switch refused.Reason {
	case mailboxes.Authentication:
		if has("SMTP") {
			return "smtp_auth_failed"
		}
		return "imap_auth_failed"
	case mailboxes.Rejected, mailboxes.Unsupported:
		if refused.Reason == mailboxes.Rejected && has("SMTP") {
			return "smtp_rejected"
		}
		return codeChannelInvalid
	case mailboxes.Unreachable:
		for _, known := range [][2]string{{"in time", "messaging_provider_timeout"}, {"TLS", "messaging_tls_error"}, {"SMTP", "smtp_error"}, {"IMAP", "imap_error"}} {
			if has(known[0]) {
				return known[1]
			}
		}
	}
	return codeUnreachable
}

func channelFailure(err error) error {
	var refused *mailboxes.Failure
	if !errors.As(err, &refused) {
		return messaging.Failed(codeUnreachable, fault.From(err).Public())
	}
	return &messaging.Failure{Code: failureCode(refused), Message: refused.Message, Permanent: !refused.Retryable()}
}

func testChannel(ctx context.Context, connection *messaging.Connection) (string, error) {
	account, err := accountOfChannel(connection)
	if err != nil {
		return "", err
	}
	if _, err := testIMAP(ctx, account.Account); err != nil {
		return "", channelFailure(err)
	}
	return "IMAP e SMTP conectados", nil
}

func sendChannel(ctx context.Context, connection *messaging.Connection, message *messaging.Outgoing) (string, error) {
	account, err := accountOfChannel(connection)
	if err != nil {
		return "", err
	}
	if _, problem := contract.NormalizeAddress(message.To); problem != "" {
		return "", messaging.Refused("messaging_invalid_recipient", "invalid e-mail address")
	}
	written := &mailboxes.Outgoing{
		MessageID: message.MessageID, From: contract.Address{Address: account.Address, Name: account.name}, To: []contract.Address{{Address: message.To, Name: message.ToName}},
		Subject: textOr(message.Subject), Text: message.Body, InReplyTo: textOr(message.InReplyTo), References: message.References,
	}
	if message.Media != nil {
		written.Attachments = []mailboxes.Attachment{{Name: message.Media.Filename, Type: message.Media.MimeType, Content: message.Media.Bytes}}
	}
	if _, err := sendSMTP(ctx, account.Account, written); err != nil {
		return "", channelFailure(err)
	}
	return message.MessageID, nil
}

func cursorOfChannel(state messaging.FetchState) *imapCursor {
	cursor := &imapCursor{Folders: map[string]folderState{}, Sent: optional(inbox)}
	if state.Validity != nil && state.LastUID != nil && max(*state.Validity, *state.LastUID) <= math.MaxUint32 {
		cursor.Folders[inbox] = folderState{uint32(*state.Validity), uint32(*state.LastUID)}
	}
	return cursor
}

func fetchChannel(ctx context.Context, connection *messaging.Connection, state messaging.FetchState, limit int) (*messaging.FetchBatch, error) {
	account, err := accountOfChannel(connection)
	if err != nil {
		return nil, err
	}
	cursor, err := payload.Encode(cursorOfChannel(state))
	if err != nil {
		return nil, err
	}
	batch, err := syncIMAP(ctx, account.Account, &mailboxes.Sync{Cursor: cursor, Since: clock.Now().Add(24 * time.Hour), Limit: limit})
	if err != nil {
		return nil, channelFailure(err)
	}
	reached, known := batch.Cursor.(*imapCursor).Folders[inbox]
	if !known {
		return &messaging.FetchBatch{State: state}, nil
	}
	validity, last := uint64(reached.Validity), uint64(reached.Last)
	if state.LastUID == nil || state.Validity == nil || *state.Validity != validity {
		return &messaging.FetchBatch{State: messaging.FetchState{Validity: &validity, LastUID: &last}}, nil
	}
	fetched, listed := &messaging.FetchBatch{State: state}, uint64(0)
	for index := range batch.Messages {
		email := &batch.Messages[index]
		if _, _, uid, valid := splitProviderID(textOr(email.ProviderID)); valid {
			listed = max(listed, uint64(uid))
			fetched.Messages = append(fetched.Messages, messaging.Fetched{UID: uint64(uid), Message: inboundOf(email, validity, uint64(uid), account.Address)})
		}
	}
	slices.SortFunc(fetched.Messages, func(left, right messaging.Fetched) int { return cmp.Compare(left.UID, right.UID) })
	if last > max(*state.LastUID, listed) {
		fetched.Messages = append(fetched.Messages, messaging.Fetched{UID: last})
	}
	return fetched, nil
}

func fetchChannelMedia(ctx context.Context, connection *messaging.Connection, ref string) (*messaging.MediaFile, error) {
	missing := messaging.Refused(codeMediaMissing, "the e-mail attachment is no longer in the mailbox")
	mark := strings.LastIndex(ref, "#")
	if mark < 0 {
		return nil, missing
	}
	index, err := strconv.ParseUint(ref[mark+1:], 10, 31)
	if err != nil {
		return nil, missing
	}
	account, err := accountOfChannel(connection)
	if err != nil {
		return nil, err
	}
	email, err := fetchIMAP(ctx, account.Account, ref[:mark])
	if err != nil {
		return nil, channelFailure(err)
	}
	if email == nil || int(index) >= len(email.Attachments) {
		return nil, missing
	}
	found := &email.Attachments[index]
	return &messaging.MediaFile{MimeType: found.Type, Filename: filled(&found.Name), Bytes: found.Content}, nil
}

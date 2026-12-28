package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/textproto"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/contracts/mailboxes"
	"aphel/fault"
	"aphel/mail"
	"aphel/mailtext"
)

const (
	imapKey = "imap"
	inbox   = "INBOX"
)

var imapProvider = &mailboxes.Provider{
	Key: imapKey, Label: "IMAP/SMTP", Connection: mailboxes.WithCredentials,
	Connect: connectIMAP, Test: testIMAP, Sync: syncIMAP, Fetch: fetchIMAP, Send: sendSMTP,
}

func currentNetwork() network {
	allowed := slices.Contains([]string{"1", "true", "TRUE", "yes"}, strings.TrimSpace(os.Getenv("EMAIL_ALLOW_PRIVATE_NETWORKS")))
	return network{private: allowed, largest: number("EMAIL_SYNC_MAX_MESSAGE_MB", 25, 1, 100) << 20}
}

type imapAccount struct {
	network
	*accountSettings
	*passwords
}

func readIMAP(settings mailboxes.Settings, credentials mailboxes.Credentials) (*imapAccount, error) {
	read, err := readAccount(settings)
	if err != nil {
		return nil, err
	}
	secret, err := readPasswords(credentials)
	return &imapAccount{currentNetwork(), read, secret}, err
}

func (a *imapAccount) open(ctx context.Context) (*imapSession, error) {
	return a.openIMAP(ctx, a.accountSettings, a.imap)
}

func (a *imapAccount) verify(ctx context.Context, findSent bool) error {
	session, err := a.open(ctx)
	if err != nil {
		return err
	}
	defer session.close()
	if findSent && a.SentFolder == "" {
		a.SentFolder, _ = session.sentFolder()
	}
	if _, err := session.examine(inbox); err != nil {
		return err
	}
	server, err := a.server(ctx)
	if err != nil {
		return err
	}
	return smtpFailure(server.Reach(ctx))
}

func connectIMAP(ctx context.Context, request *mailboxes.Request) (*mailboxes.Connected, error) {
	account, err := readIMAP(request.Settings, request.Credentials)
	if err != nil {
		return nil, err
	}
	if err := account.verify(ctx, true); err != nil {
		return nil, err
	}
	return &mailboxes.Connected{Address: account.Address, Settings: account.stored(), Credentials: keptPasswords(request.Credentials)}, nil
}

func testIMAP(ctx context.Context, known *mailboxes.Account) (mailboxes.Credentials, error) {
	account, err := readIMAP(known.Settings, known.Credentials)
	if err != nil {
		return nil, err
	}
	return nil, account.verify(ctx, false)
}

func (a *imapAccount) server(ctx context.Context) (*mail.Server, error) {
	address, err := a.resolve(ctx, a.SMTPHost)
	return &mail.Server{Host: a.SMTPHost, Address: address, Port: a.SMTPPort, Security: a.SMTPSecurity, Username: a.SMTPUsername, Password: a.smtp}, err
}

func smtpFailure(err error) error {
	var refused *textproto.Error
	var slow net.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refused) && slices.Contains([]int{530, 534, 535}, refused.Code):
		return mailboxes.Fail(mailboxes.Authentication, "the SMTP server rejected the user name or password")
	case errors.As(err, &refused) && refused.Code >= 500:
		return mailboxes.Fail(mailboxes.Rejected, "the SMTP server rejected the message (code %d)", refused.Code)
	case errors.As(err, &refused):
		return mailboxes.Fail(mailboxes.Unreachable, "the SMTP server could not take the message now (code %d)", refused.Code)
	case errors.As(err, &slow) && slow.Timeout():
		return mailboxes.Fail(mailboxes.Unreachable, "the SMTP server did not answer in time")
	}
	return mailboxes.Fail(mailboxes.Unreachable, "the SMTP server could not take the message now (code -)")
}

type folderState struct {
	Validity uint32 `json:"uid_validity"`
	Last     uint32 `json:"last_uid"`
}

type imapCursor struct {
	Folders map[string]folderState `json:"folders"`
	Sent    *string                `json:"sent_folder"`
}

func readCursor(written json.RawMessage) *imapCursor {
	cursor := &imapCursor{}
	if json.Unmarshal(written, cursor) != nil {
		cursor = &imapCursor{}
	}
	if cursor.Folders == nil {
		cursor.Folders = map[string]folderState{}
	}
	return cursor
}

func syncIMAP(ctx context.Context, known *mailboxes.Account, wanted *mailboxes.Sync) (*mailboxes.Batch, error) {
	account, err := readIMAP(known.Settings, known.Credentials)
	if err != nil {
		return nil, err
	}
	session, err := account.open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.close()
	cursor := readCursor(wanted.Cursor)
	if cursor.Sent == nil {
		sent := account.SentFolder
		if sent == "" {
			sent, _ = session.sentFolder()
		}
		cursor.Sent = optional(sent)
	}
	folders := []folder{{name: inbox}}
	if cursor.Sent != nil && !strings.EqualFold(*cursor.Sent, inbox) {
		folders = append(folders, folder{*cursor.Sent, true})
	}
	batch, limit := &mailboxes.Batch{Cursor: cursor}, max(wanted.Limit, 1)
	for _, from := range folders {
		remaining := limit - len(batch.Messages)
		if remaining <= 0 {
			batch.More = true
			break
		}
		more, err := account.readFolder(session, from, cursor, wanted.Since, remaining, batch)
		if err != nil && from.sent {
			slog.Warn("could not read the sent folder", "error", err)
			continue
		}
		if err != nil {
			return nil, err
		}
		batch.More = batch.More || more
	}
	return batch, nil
}

func (a *imapAccount) readFolder(session *imapSession, from folder, cursor *imapCursor, since time.Time, limit int, batch *mailboxes.Batch) (more bool, err error) {
	opened, err := session.examine(from.name)
	if err != nil {
		return false, err
	}
	state, resumed := cursor.Folders[from.name]
	resumed = resumed && state.Validity == opened.validity
	criteria := "SINCE " + since.Format("02-Jan-2006")
	if !resumed {
		state = folderState{Validity: opened.validity}
	} else {
		criteria = fmt.Sprintf("UID %d:*", min(uint64(state.Last)+1, math.MaxUint32))
	}
	found, err := session.search(criteria)
	if err != nil {
		return false, err
	}
	uids := slices.DeleteFunc(found, func(uid uint32) bool { return uid <= state.Last })
	slices.Sort(uids)
	if more = len(uids) > limit; more {
		uids = uids[:limit]
	}
	if len(uids) > 0 {
		state.Last = uids[len(uids)-1]
	} else if !resumed {
		state.Last = max(opened.next, 1) - 1
	}
	messages, err := a.contents(session, from, state.Validity, uids)
	if err != nil {
		return false, err
	}
	batch.Messages = append(batch.Messages, messages...)
	cursor.Folders[from.name] = state
	return more, nil
}

func (a *imapAccount) contents(session *imapSession, from folder, validity uint32, uids []uint32) ([]mailboxes.Fetched, error) {
	sizes, err := session.fetch(uids, "(UID RFC822.SIZE)")
	if err != nil {
		return nil, err
	}
	var small, large []uint32
	for _, uid := range uids {
		if known := sizes[uid]; known != nil && known.size > a.largest {
			large = append(large, uid)
		} else {
			small = append(small, uid)
		}
	}
	whole, err := session.fetch(small, "(UID BODY.PEEK[])")
	if err != nil {
		return nil, err
	}
	headers, err := session.fetch(large, "(UID BODY.PEEK[HEADER])")
	if err != nil {
		return nil, err
	}
	var messages []mailboxes.Fetched
	for _, uid := range uids {
		part := whole[uid]
		if slices.Contains(large, uid) {
			part = headers[uid]
		}
		if part == nil || part.content == nil {
			continue
		}
		message := read(part.content, fmt.Sprintf("%s:%d:%d", from.name, validity, uid), from.sent)
		if message == nil {
			continue
		}
		if slices.Contains(large, uid) {
			message.Text, message.HTML, message.Attachments = nil, nil, nil
		}
		messages = append(messages, *message)
	}
	return messages, nil
}

func read(content []byte, providerID string, sent bool) *mailboxes.Fetched {
	message := mailboxes.Parse(content)
	if message != nil {
		message.ProviderID, message.SentByAccount = &providerID, sent
	}
	return message
}

func splitProviderID(written string) (name string, validity, uid uint32, valid bool) {
	last := strings.LastIndex(written, ":")
	if last < 0 {
		return "", 0, 0, false
	}
	first := strings.LastIndex(written[:last], ":")
	if first < 1 {
		return "", 0, 0, false
	}
	parsedValidity, wrongValidity := strconv.ParseUint(written[first+1:last], 10, 32)
	parsedUID, wrongUID := strconv.ParseUint(written[last+1:], 10, 32)
	return written[:first], uint32(parsedValidity), uint32(parsedUID), wrongValidity == nil && wrongUID == nil
}

func fetchIMAP(ctx context.Context, known *mailboxes.Account, id string) (*mailboxes.Fetched, error) {
	name, validity, uid, valid := splitProviderID(id)
	if !valid {
		return nil, nil
	}
	account, err := readIMAP(known.Settings, known.Credentials)
	if err != nil {
		return nil, err
	}
	session, err := account.open(ctx)
	if err != nil {
		return nil, err
	}
	defer session.close()
	opened, err := session.examine(name)
	if err != nil || opened.validity != validity {
		return nil, err
	}
	sizes, err := session.fetch([]uint32{uid}, "(UID RFC822.SIZE)")
	if err != nil || sizes[uid] == nil || sizes[uid].size > account.largest {
		return nil, err
	}
	whole, err := session.fetch([]uint32{uid}, "(UID BODY.PEEK[])")
	if err != nil || whole[uid] == nil || whole[uid].content == nil {
		return nil, err
	}
	return read(whole[uid].content, id, !strings.EqualFold(name, inbox)), nil
}

func sendSMTP(ctx context.Context, known *mailboxes.Account, message *mailboxes.Outgoing) (*mailboxes.Sent, error) {
	account, err := readIMAP(known.Settings, known.Credentials)
	if err != nil {
		return nil, err
	}
	content, err := message.Build()
	if err != nil {
		return nil, mailboxes.Fail(mailboxes.Rejected, "%s", fault.From(err).Message)
	}
	server, err := account.server(ctx)
	if err != nil {
		return nil, err
	}
	var to []string
	for _, recipient := range slices.Concat(message.To, message.Cc, message.Bcc) {
		to = append(to, recipient.Address)
	}
	if err := server.Submit(ctx, message.From.Address, to, content); err != nil {
		return nil, smtpFailure(err)
	}
	if !account.savesSent() {
		if err := account.keepSent(ctx, content); err != nil {
			slog.Warn("could not store the sent message in the sent folder", "mailbox_id", known.MailboxID, "error", err)
		}
	}
	return &mailboxes.Sent{MessageID: mailtext.MessageID(message.MessageID)}, nil
}

func (a *imapAccount) keepSent(ctx context.Context, content []byte) error {
	session, err := a.open(ctx)
	if err != nil {
		return err
	}
	defer session.close()
	if a.SentFolder == "" {
		a.SentFolder, _ = session.sentFolder()
	}
	if a.SentFolder == "" {
		return mailboxes.Fail(mailboxes.Unsupported, "the mailbox has no sent folder")
	}
	return session.append(a.SentFolder, content)
}

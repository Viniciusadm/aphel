package email

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"aphel/contracts/mailboxes"
	"aphel/mail"
	policy "aphel/outbound"
)

const (
	connecting   = 15 * time.Second
	answering    = 60 * time.Second
	largestReply = 200 << 20

	tooSlow = "the mail server did not answer in time"
)

type network struct {
	private bool
	largest int
}

func (n network) resolve(ctx context.Context, host string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, connecting)
	defer cancel()
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if errors.Is(err, context.DeadlineExceeded) {
		return "", mailboxes.Fail(mailboxes.Unreachable, tooSlow)
	}
	if err != nil || len(found) == 0 {
		return "", mailboxes.Fail(mailboxes.Unreachable, "could not resolve the host %s", host)
	}
	for _, address := range found {
		if !n.private && !policy.Public(address.Unmap()) {
			return "", mailboxes.Fail(mailboxes.Rejected, "the host %s resolves to a private or reserved address", host)
		}
	}
	return preferred(found).String(), nil
}

func preferred(found []netip.Addr) netip.Addr {
	for _, address := range found {
		if address.Unmap().Is4() {
			return address.Unmap()
		}
	}
	return found[0]
}

type imapSession struct {
	connection net.Conn
	reader     *bufio.Reader
	tag        int
}

type imapReply struct {
	text     string
	literals [][]byte
}

var literalMark = regexp.MustCompile(`\{(\d+)\+?\}$`)

func imapFailure(err error) error {
	var slow net.Error
	if errors.As(err, &slow) && slow.Timeout() {
		return mailboxes.Fail(mailboxes.Unreachable, tooSlow)
	}
	return mailboxes.Fail(mailboxes.Unreachable, "the IMAP server returned an error: %v", err)
}

func (n network) openIMAP(ctx context.Context, settings *accountSettings, password string) (*imapSession, error) {
	address, err := n.resolve(ctx, settings.IMAPHost)
	if err != nil {
		return nil, err
	}
	connection, err := (&net.Dialer{Timeout: connecting}).DialContext(ctx, "tcp", net.JoinHostPort(address, strconv.Itoa(settings.IMAPPort)))
	if err != nil {
		var slow net.Error
		if errors.As(err, &slow) && slow.Timeout() {
			return nil, mailboxes.Fail(mailboxes.Unreachable, tooSlow)
		}
		return nil, mailboxes.Fail(mailboxes.Unreachable, "could not connect to the IMAP server")
	}
	session := &imapSession{connection: connection}
	if err := session.start(ctx, settings, password); err != nil {
		connection.Close()
		return nil, err
	}
	return session, nil
}

func (s *imapSession) start(ctx context.Context, settings *accountSettings, password string) error {
	if settings.IMAPSecurity == mail.SecurityTLS {
		if err := s.encrypt(ctx, settings.IMAPHost); err != nil {
			return err
		}
	}
	s.reader = bufio.NewReader(s.connection)
	s.connection.SetDeadline(time.Now().Add(answering))
	if _, err := s.read(); err != nil {
		if errors.Is(err, io.EOF) {
			return mailboxes.Fail(mailboxes.Unreachable, "the IMAP server closed the connection")
		}
		return imapFailure(err)
	}
	if settings.IMAPSecurity == mail.SecurityStartTLS {
		if _, err := s.command("STARTTLS"); err != nil {
			return mailboxes.Fail(mailboxes.Unreachable, "the IMAP server refused STARTTLS")
		}
		if err := s.encrypt(ctx, settings.IMAPHost); err != nil {
			return err
		}
		s.reader = bufio.NewReader(s.connection)
	}
	rejected := mailboxes.Fail(mailboxes.Authentication, "the IMAP server rejected the user name or password")
	if strings.ContainsAny(settings.Username+password, "\r\n\x00") {
		return rejected
	}
	if _, err := s.command("LOGIN " + quoted(settings.Username) + " " + quoted(password)); err != nil {
		return rejected
	}
	return nil
}

func (s *imapSession) encrypt(ctx context.Context, host string) error {
	ctx, cancel := context.WithTimeout(ctx, connecting)
	defer cancel()
	secured := tls.Client(s.connection, &tls.Config{ServerName: host})
	if err := secured.HandshakeContext(ctx); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return mailboxes.Fail(mailboxes.Unreachable, tooSlow)
		}
		return mailboxes.Fail(mailboxes.Unreachable, "the TLS handshake failed: %v", err)
	}
	s.connection = secured
	return nil
}

func quoted(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
}

func (s *imapSession) read() (*imapReply, error) {
	reply, size := &imapReply{}, 0
	for {
		line, err := s.reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		reply.text += strings.TrimRight(line, "\r\n")
		mark := literalMark.FindStringSubmatch(reply.text)
		if mark == nil {
			return reply, nil
		}
		length, err := strconv.Atoi(mark[1])
		if size += length; err != nil || size > largestReply {
			return nil, errors.New("the answer is too large")
		}
		literal := make([]byte, length)
		if _, err := io.ReadFull(s.reader, literal); err != nil {
			return nil, err
		}
		reply.literals = append(reply.literals, literal)
		reply.text += " "
	}
}

func (s *imapSession) send(text string) (tag string, err error) {
	s.tag++
	tag = fmt.Sprintf("A%04d", s.tag)
	s.connection.SetDeadline(time.Now().Add(answering))
	_, err = io.WriteString(s.connection, tag+" "+text+"\r\n")
	return tag, err
}

func (s *imapSession) finish(tag string) ([]*imapReply, error) {
	var replies []*imapReply
	for {
		reply, err := s.read()
		if err != nil {
			return nil, err
		}
		status, tagged := strings.CutPrefix(reply.text, tag+" ")
		if !tagged {
			replies = append(replies, reply)
			continue
		}
		if word, _, _ := strings.Cut(status, " "); !strings.EqualFold(word, "OK") {
			return nil, errors.New(status)
		}
		return replies, nil
	}
}

func (s *imapSession) command(text string) ([]*imapReply, error) {
	tag, err := s.send(text)
	if err != nil {
		return nil, imapFailure(err)
	}
	replies, err := s.finish(tag)
	if err != nil {
		return nil, imapFailure(err)
	}
	return replies, nil
}

func (s *imapSession) close() {
	_, _ = s.command("LOGOUT")
	s.connection.Close()
}

type selected struct{ validity, next uint32 }

var selectionCode = regexp.MustCompile(`(?i)\[(UIDVALIDITY|UIDNEXT) (\d+)\]`)

func (s *imapSession) examine(folder string) (*selected, error) {
	replies, err := s.command("EXAMINE " + quoted(folder))
	if err != nil {
		return nil, err
	}
	found := &selected{next: 1}
	for _, reply := range replies {
		if code := selectionCode.FindStringSubmatch(reply.text); code != nil {
			number, _ := strconv.ParseUint(code[2], 10, 32)
			if strings.EqualFold(code[1], "UIDNEXT") {
				found.next = uint32(number)
			} else {
				found.validity = uint32(number)
			}
		}
	}
	return found, nil
}

func (s *imapSession) search(criteria string) ([]uint32, error) {
	replies, err := s.command("UID SEARCH " + criteria)
	if err != nil {
		return nil, err
	}
	var found []uint32
	for _, reply := range replies {
		words := strings.Fields(reply.text)
		if len(words) < 2 || words[0] != "*" || !strings.EqualFold(words[1], "SEARCH") {
			continue
		}
		for _, word := range words[2:] {
			if number, err := strconv.ParseUint(word, 10, 32); err == nil {
				found = append(found, uint32(number))
			}
		}
	}
	return found, nil
}

type fetchedPart struct {
	uid     uint32
	size    int
	content []byte
}

var (
	fetchReply  = regexp.MustCompile(`(?i)^\* \d+ FETCH `)
	quotedPart  = regexp.MustCompile(`(?i)BODY\[[A-Z]*\] "((?:[^"\\]|\\.)*)"`)
	fetchedUID  = regexp.MustCompile(`(?i)\bUID (\d+)`)
	fetchedSize = regexp.MustCompile(`(?i)\bRFC822\.SIZE (\d+)`)
	escapedMark = regexp.MustCompile(`\\(.)`)
)

func (r *imapReply) part() *fetchedPart {
	text, found := r.text, &fetchedPart{}
	if len(r.literals) > 0 {
		found.content = r.literals[0]
	} else if inline := quotedPart.FindStringSubmatch(text); inline != nil {
		found.content = []byte(escapedMark.ReplaceAllString(inline[1], "$1"))
		text = strings.Replace(text, inline[0], "", 1)
	}
	uid := fetchedUID.FindStringSubmatch(text)
	if uid == nil {
		return nil
	}
	number, _ := strconv.ParseUint(uid[1], 10, 32)
	found.uid = uint32(number)
	if size := fetchedSize.FindStringSubmatch(text); size != nil {
		found.size, _ = strconv.Atoi(size[1])
	}
	return found
}

func (s *imapSession) fetch(uids []uint32, wanted string) (map[uint32]*fetchedPart, error) {
	found := map[uint32]*fetchedPart{}
	if len(uids) == 0 {
		return found, nil
	}
	set := make([]string, len(uids))
	for index, uid := range uids {
		set[index] = strconv.FormatUint(uint64(uid), 10)
	}
	replies, err := s.command("UID FETCH " + strings.Join(set, ",") + " " + wanted)
	if err != nil {
		return nil, err
	}
	for _, reply := range replies {
		if !fetchReply.MatchString(reply.text) {
			continue
		}
		if part := reply.part(); part != nil && (found[part.uid] == nil || part.content != nil) {
			found[part.uid] = part
		}
	}
	return found, nil
}

func (s *imapSession) append(folder string, content []byte) error {
	tag, err := s.send(fmt.Sprintf(`APPEND %s (\Seen) {%d}`, quoted(folder), len(content)))
	if err != nil {
		return imapFailure(err)
	}
	for {
		reply, err := s.read()
		if err != nil {
			return imapFailure(err)
		}
		if strings.HasPrefix(reply.text, tag+" ") {
			return imapFailure(errors.New(strings.TrimPrefix(reply.text, tag+" ")))
		}
		if strings.HasPrefix(reply.text, "+") {
			break
		}
	}
	if _, err := s.connection.Write(append(content[:len(content):len(content)], "\r\n"...)); err != nil {
		return imapFailure(err)
	}
	if _, err := s.finish(tag); err != nil {
		return imapFailure(err)
	}
	return nil
}

var folderReply = regexp.MustCompile(`(?i)^\* LIST \(([^)]*)\) (?:"(?:[^"\\]|\\.)*"|NIL) ?(.*)$`)

type folder struct {
	name string
	sent bool
}

func (r *imapReply) folder() *folder {
	parts := folderReply.FindStringSubmatch(r.text)
	if parts == nil {
		return nil
	}
	name := strings.TrimSpace(parts[2])
	switch {
	case len(r.literals) > 0:
		name = string(r.literals[0])
	case strings.HasPrefix(name, `"`):
		name = escapedMark.ReplaceAllString(strings.TrimSuffix(name[1:], `"`), "$1")
	}
	return &folder{name, strings.Contains(strings.ToLower(parts[1])+" ", `\sent `)}
}

var usualSentFolders = []string{"Sent", "Sent Items", "Sent Messages", "Sent Mail", "INBOX.Sent", "INBOX/Sent", "Enviados", "Itens Enviados"}

func (s *imapSession) sentFolder() (string, error) {
	replies, err := s.command(`LIST "" *`)
	if err != nil {
		return "", err
	}
	var folders []*folder
	for _, reply := range replies {
		if known := reply.folder(); known != nil {
			if known.sent {
				return known.name, nil
			}
			folders = append(folders, known)
		}
	}
	for _, usual := range usualSentFolders {
		for _, known := range folders {
			if strings.EqualFold(known.name, usual) {
				return known.name, nil
			}
		}
	}
	return "", nil
}

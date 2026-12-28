package messaging

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/messaging"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/mailtext"
	"aphel/record"
	"aphel/records"
)

const (
	usualPage     = 25
	largestPage   = 100
	mostMessages  = 300
	mostMailboxes = 50
	longestSearch = 100

	unassigned = "none"

	designedView = "designed"
	simpleView   = "simple"
)

type filter struct {
	channelID string
	status    string
	assignee  string
	linked    *change.Ref
	unread    bool
	search    string
	hidden    messaging.SenderRules
	reach     *reach
}

type written struct {
	values   url.Values
	problems fault.Problems
}

func (w *written) id(key string) string {
	text := strings.TrimSpace(w.values.Get(key))
	id, valid := clock.ParseID(text)
	if text != "" && !valid {
		w.problems.Check(key, "identificador inválido")
	}
	return id
}

func (w *written) number(key string, usual, most int, problem string) int {
	text := w.values.Get(key)
	if text == "" {
		return usual
	}
	number, err := strconv.ParseUint(text, 10, 32)
	if err != nil || number < 1 || most > 0 && number > uint64(most) {
		w.problems.Check(key, problem)
		return usual
	}
	return int(number)
}

func (w *written) record() *change.Ref {
	kind, id := strings.TrimSpace(w.values.Get("record_type")), w.id("record_id")
	switch {
	case kind != "" && id != "" && record.ValidType(kind):
		return &change.Ref{Type: kind, ID: id}
	case kind != "" && id != "":
		w.problems.Check("record_type", "tipo inválido")
	case kind != "" || id != "":
		w.problems.Check("record_id", "informe record_type e record_id juntos")
	}
	return nil
}

func (w *written) assignee(scope *access.Scope) string {
	switch text := w.values.Get("assignee"); text {
	case "", "any":
		return ""
	case "me":
		return scope.UserID
	case unassigned:
		return unassigned
	default:
		id, valid := clock.ParseID(text)
		if !valid {
			w.problems.Check("assignee", "use me, none, any ou um id de usuário")
		}
		return id
	}
}

func parseFilter(scope *access.Scope, values url.Values) (*filter, httpapi.Page, error) {
	given := &written{values: values}
	wanted := &filter{channelID: given.id("channel_id"), linked: given.record()}
	if wanted.status = values.Get("status"); wanted.status != "" && !slices.Contains(state("").Choices(), wanted.status) {
		given.problems.Check("status", "use open, pending ou resolved")
	}
	wanted.assignee = given.assignee(scope)
	wanted.unread = slices.Contains([]string{"true", "1"}, values.Get("unread"))
	wanted.search = mailtext.SingleLine(values.Get("search"), longestSearch)
	page := httpapi.Page{Number: given.number("page", 1, 0, "página inválida"), Size: given.number("per_page", usualPage, largestPage, "use de 1 a 100")}
	if len(given.problems) > 0 {
		return nil, page, refused(codeInvalidQuery, "invalid query", given.problems...)
	}
	return wanted, page, nil
}

func listConversations(ctx context.Context, values url.Values) ([]Summary, int, httpapi.Page, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, httpapi.Page{}, err
	}
	allowed, err := reachOf(scope, canView)
	if err != nil {
		return nil, 0, httpapi.Page{}, err
	}
	wanted, page, err := parseFilter(scope, values)
	if err != nil {
		return nil, 0, page, err
	}
	if wanted.reach = allowed; wanted.linked == nil {
		wanted.hidden, err = messaging.FindSenderRules(ctx)
	} else if owned, failure := ownedAndReadable(ctx, wanted.linked.Type, wanted.linked.ID); owned || failure != nil {
		wanted.reach, err = &reach{everything: true}, failure
	}
	if err != nil {
		return nil, 0, page, err
	}
	found, total, err := listStored(ctx, wanted, page.Offset(), page.Size)
	if err != nil {
		return nil, 0, page, err
	}
	known, err := allChannels(ctx)
	if err != nil {
		return nil, 0, page, err
	}
	shown, err := summaries(ctx, known, found...)
	return shown, total, page, err
}

func summaries(ctx context.Context, known []*channel, found ...*conversation) ([]Summary, error) {
	var links []change.Ref
	for _, one := range found {
		links = append(links, one.links...)
	}
	labels, err := records.LabelsOf(ctx, links)
	if err != nil {
		return nil, err
	}
	shown := make([]Summary, 0, len(found))
	for _, one := range found {
		if own := withID(known, one.channelID); own != nil {
			shown = append(shown, one.summary(own, labels))
		}
	}
	return shown, nil
}

func (c *channel) described() ConversationChannel {
	described := ConversationChannel{
		Available: c.enabled != nil, UsesReferences: c.threaded(), ID: c.id, Name: c.name, Kind: c.kind, Address: c.address(), Active: c.active,
	}
	if c.compiled != nil {
		described.MaxBody = c.compiled.MaxBody()
	}
	if window := c.window(); window != nil {
		described.Window = &window.Seconds
	}
	return described
}

func (f *conversation) summary(own *channel, labels map[change.Ref]records.Label) Summary {
	shown := Summary{
		ID: f.id, Channel: own.described(), Peer: f.peer, PeerName: f.peerName, Subject: f.subject, Status: f.status, Assignee: f.assignee, Handler: f.handler,
		Unread: f.unread, LastMessageAt: clock.Moment{Time: f.lastMessageAt}, Preview: f.preview, Direction: f.direction, Links: make([]LinkedRecord, len(f.links)),
		WindowEndsAt: moment(own.replyUntil(f)), CreatedAt: clock.Moment{Time: f.createdAt},
	}
	for index, link := range f.links {
		label, accessible := labels[link]
		shown.Links[index] = LinkedRecord{RecordType: link.Type, ID: link.ID, Title: optional(textOr(label.Title)), Accessible: accessible}
	}
	return shown
}

func (f *conversation) shown(ctx context.Context) (*Summary, error) {
	own, err := findChannel(ctx, f.channelID)
	if err != nil {
		return nil, err
	}
	if own == nil {
		return nil, noConversation()
	}
	found, err := summaries(ctx, []*channel{own}, f)
	if err != nil {
		return nil, err
	}
	return &found[0], nil
}

func (m *message) shown(attached []*attachment) MessageItem {
	shown := MessageItem{
		ID: m.id, Direction: m.direction, Sender: m.sender, SenderName: m.senderName, Subject: m.subject, Body: m.body, Type: m.kind, Status: m.status, ErrorCode: m.errorCode,
		ErrorMessage: m.errorMessage, SentBy: m.sentBy, SentByService: m.sentByService, ProviderAt: m.providerAt, SentAt: m.sentAt, DeliveredAt: m.deliveredAt, ReadAt: m.readAt,
		CreatedAt: clock.Moment{Time: m.createdAt}, OptionID: m.optionID, Content: m.content, Attachments: []AttachmentItem{},
	}
	if line, quoted := mailtext.QuoteLine(m.body); quoted {
		shown.QuoteLine = &line
	}
	if m.designed != nil {
		view := simpleView
		if *m.designed {
			view = designedView
		}
		shown.HTML = &view
	}
	for _, item := range attached {
		if item.messageID == m.id {
			shown.Attachments = append(shown.Attachments, AttachmentItem{
				ID: item.id, Kind: item.kind, MimeType: item.mimeType, Filename: item.filename, Size: item.size, Status: item.status, Downloadable: item.fileID != nil,
				Transcript: item.transcript, TranscriptStatus: item.transcriptStatus,
			})
		}
	}
	return shown
}

func getConversation(ctx context.Context, id string) (*Detail, error) {
	found, err := reachable(ctx, canView, id)
	if err != nil {
		return nil, err
	}
	detail := &Detail{Messages: []MessageItem{}}
	if detail.Transfer, err = transferInfo(ctx, found.id); err != nil {
		return nil, err
	}
	written, err := messagesOf(ctx, found.id, mostMessages)
	if err != nil {
		return nil, err
	}
	if detail.TotalMessages = len(written); len(written) == mostMessages {
		if detail.TotalMessages, err = countMessages(ctx, found.id); err != nil {
			return nil, err
		}
	}
	ids := make([]string, len(written))
	for index, one := range written {
		ids[index] = one.id
	}
	attached, err := attachmentsOf(ctx, ids...)
	if err != nil {
		return nil, err
	}
	for _, one := range written {
		detail.Messages = append(detail.Messages, one.shown(attached))
	}
	detail.Conversation, err = found.shown(ctx)
	return detail, err
}

type ReceivingMailbox struct {
	RecordType     string     `json:"record_type"`
	RecordID       string     `json:"record_id"`
	Name           string     `json:"name"`
	Address        string     `json:"address"`
	Kind           string     `json:"kind"`
	ConversationID string     `json:"conversation_id"`
	ChannelID      string     `json:"channel_id"`
	MovedTo        *reference `json:"moved_to"`
	CanTransfer    bool       `json:"can_transfer"`
}

func readableAmong(ctx context.Context, listed string) ([]change.Ref, error) {
	wanted := slices.DeleteFunc(strings.Split(listed, ","), func(item string) bool { return strings.TrimSpace(item) == "" })
	if len(wanted) > mostMailboxes {
		return nil, refused(codeInvalidQuery, "ask for at most 50 records")
	}
	var found []change.Ref
	for _, item := range wanted {
		item = strings.TrimSpace(item)
		at := strings.LastIndex(item, ":")
		if at < 0 {
			continue
		}
		if subject, refusal := records.Accessible(ctx, item[:at], item[at+1:], records.Reading); refusal == nil {
			found = append(found, subject)
		}
	}
	return found, nil
}

func (r *reach) movable(ctx context.Context, conversationID string) (bool, error) {
	if r == nil || r.everything {
		return r != nil, nil
	}
	found, err := storedConversation(ctx, conversationID)
	if err != nil || found == nil {
		return false, err
	}
	return r.includes(ctx, found)
}

func listMailboxes(ctx context.Context, listed string) ([]ReceivingMailbox, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	subjects, err := readableAmong(ctx, listed)
	if err != nil {
		return nil, err
	}
	shown := []ReceivingMailbox{}
	found, err := mailboxesOf(ctx, subjects)
	if err != nil || len(found) == 0 {
		return shown, err
	}
	known, err := allChannels(ctx)
	if err != nil {
		return nil, err
	}
	var moving *reach
	if scope.Has(canView) && scope.Has(canReply) {
		if moving, err = reachOf(scope, canReply); err != nil {
			return nil, err
		}
	}
	targets, seen := len(transferable(known)), map[change.Ref]bool{}
	for _, one := range found {
		first, current := withID(known, one.receivedIn), withID(known, one.channelID)
		if first == nil || current == nil || seen[one.subject] {
			continue
		}
		seen[one.subject] = true
		view := ReceivingMailbox{
			RecordType: one.subject.Type, RecordID: one.subject.ID, Name: first.name, Address: first.address(), Kind: first.kind,
			ConversationID: one.conversationID, ChannelID: current.id,
		}
		if current != first {
			moved := current.reference()
			view.MovedTo = &moved
		}
		if targets > 1 && current.threaded() {
			if view.CanTransfer, err = moving.movable(ctx, one.conversationID); err != nil {
				return nil, err
			}
		}
		shown = append(shown, view)
	}
	return shown, nil
}

type Formatted struct {
	HTML string `json:"html"`
}

func formatted(ctx context.Context, conversationID, messageID string) (*Formatted, error) {
	found, err := reachable(ctx, canView, conversationID)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(messageID)
	if !valid {
		return nil, noConversation()
	}
	html, err := storedHTML(ctx, found.id, id)
	if err != nil {
		return nil, err
	}
	if html == nil {
		return nil, noConversation()
	}
	return &Formatted{*html}, nil
}

func markConversationRead(ctx context.Context, id string) error {
	found, err := reachable(ctx, canView, id)
	if err != nil {
		return err
	}
	return markRead(ctx, found.id)
}

func serveAttachment(w http.ResponseWriter, r *http.Request, written string) error {
	ctx := r.Context()
	if err := access.Require(ctx, canView); err != nil {
		return err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return noAttachment()
	}
	item, err := storedAttachment(ctx, id)
	if err != nil {
		return err
	}
	if item == nil {
		return noAttachment()
	}
	owner, err := storedMessage(ctx, item.messageID)
	if err != nil {
		return err
	}
	if owner == nil {
		return noAttachment()
	}
	if _, refusal := reachable(ctx, canView, owner.conversationID); refusal != nil || item.fileID == nil {
		return noAttachment()
	}
	file, err := files.Find(ctx, *item.fileID)
	if err != nil {
		return err
	}
	if file == nil {
		return noAttachment()
	}
	if item.filename != nil {
		file.Name = *item.filename
	}
	if item.mimeType != nil {
		file.Type = *item.mimeType
	}
	return file.Serve(w, r)
}

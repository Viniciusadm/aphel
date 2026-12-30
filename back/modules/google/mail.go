package google

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"aphel/contracts/mailboxes"
	"aphel/contracts/work_account"
	"aphel/fault"
	"aphel/oauth"
)

const (
	gmailURL     = "https://gmail.googleapis.com/gmail/v1/users/me"
	largestPage  = 500
	phaseInitial = "initial"
	phaseHistory = "history"
)

var skippedLabels = []string{"DRAFT", "SPAM"}

type position string

func (p *position) UnmarshalJSON(content []byte) error {
	*p = position(strings.Trim(string(content), `"`))
	if *p == "null" {
		*p = ""
	}
	return nil
}

type cursor struct {
	Phase   *string   `json:"phase"`
	History *position `json:"history_id"`
	Page    *string   `json:"page_token"`
}

type listing struct {
	ids  []string
	next cursor
	more bool
}

type message struct {
	ID       string   `json:"id"`
	ThreadID *string  `json:"threadId"`
	Labels   []string `json:"labelIds"`
	Raw      string   `json:"raw"`
	Received string   `json:"internalDate"`
}

func (m *message) skipped() bool {
	return slices.ContainsFunc(m.Labels, func(label string) bool { return slices.Contains(skippedLabels, label) })
}

type mailPage struct {
	Messages []message `json:"messages"`
	History  []struct {
		Added []struct {
			Message message `json:"message"`
		} `json:"messagesAdded"`
	} `json:"history"`
	HistoryID position `json:"historyId"`
	NextPage  string   `json:"nextPageToken"`
}

type mailProfile struct {
	Address   string   `json:"emailAddress"`
	HistoryID position `json:"historyId"`
}

func fetch[T any](ctx context.Context, token, path string, parameters ...oauth.Parameter) (answer T, err error) {
	address := gmailURL + path
	if len(parameters) > 0 {
		address += "?" + oauth.EncodeParameters(parameters)
	}
	request, err := http.NewRequest(http.MethodGet, address, http.NoBody)
	if err != nil {
		return answer, err
	}
	return mailboxes.FetchJSON[T](ctx, token, request)
}

func profile(ctx context.Context, token string) (*work_account.Profile, error) {
	found, err := fetch[mailProfile](ctx, token, "/profile")
	if err != nil {
		return nil, err
	}
	if found.Address == "" {
		return nil, fault.New(fault.Validation, mailboxes.CodeAPIFailed, "Gmail answered without an address")
	}
	return &work_account.Profile{Address: strings.ToLower(found.Address)}, nil
}

func listed(limit int, page *string, parameters ...oauth.Parameter) []oauth.Parameter {
	parameters = append(parameters, oauth.Parameter{Name: "maxResults", Value: strconv.Itoa(min(max(limit, 1), largestPage))})
	if page != nil {
		parameters = append(parameters, oauth.Parameter{Name: "pageToken", Value: *page})
	}
	return parameters
}

func (l *listing) follow(phase string, history *position, page string) *listing {
	l.more = page != ""
	if l.next = (cursor{Phase: &phase, History: history}); l.more {
		l.next.Page = &page
	}
	return l
}

func listAll(ctx context.Context, token string, wanted *mailboxes.Sync, from cursor) (*listing, error) {
	history := from.History
	if history == nil {
		found, err := fetch[mailProfile](ctx, token, "/profile")
		if err != nil {
			return nil, err
		}
		if found.HistoryID != "" {
			history = &found.HistoryID
		}
	}
	page, err := fetch[mailPage](ctx, token, "/messages",
		listed(wanted.Limit, from.Page, oauth.Parameter{Name: "q", Value: "after:" + strconv.FormatInt(wanted.Since.Unix(), 10)})...)
	if err != nil {
		return nil, err
	}
	found := &listing{}
	for index := range page.Messages {
		if id := page.Messages[index].ID; id != "" {
			found.ids = append(found.ids, id)
		}
	}
	phase := phaseHistory
	if page.NextPage != "" {
		phase = phaseInitial
	}
	return found.follow(phase, history, page.NextPage), nil
}

func listHistory(ctx context.Context, token string, wanted *mailboxes.Sync, from cursor) (*listing, error) {
	page, err := fetch[mailPage](ctx, token, "/history",
		listed(wanted.Limit, from.Page, oauth.Parameter{Name: "startHistoryId", Value: string(*from.History)}, oauth.Parameter{Name: "historyTypes", Value: "messageAdded"})...)
	if err != nil {
		return nil, err
	}
	found := &listing{}
	for _, entry := range page.History {
		for index := range entry.Added {
			added := &entry.Added[index].Message
			if added.ID != "" && !added.skipped() && !slices.Contains(found.ids, added.ID) {
				found.ids = append(found.ids, added.ID)
			}
		}
	}
	reached := *from.History
	if page.NextPage == "" {
		reached = cmp.Or(page.HistoryID, reached)
	}
	return found.follow(phaseHistory, &reached, page.NextPage), nil
}

func list(ctx context.Context, token string, wanted *mailboxes.Sync) (*listing, error) {
	var from cursor
	if len(wanted.Cursor) > 0 && json.Unmarshal(wanted.Cursor, &from) != nil {
		from = cursor{}
	}
	switch phase := from.Phase; {
	case phase != nil && *phase == phaseHistory && from.History != nil:
		found, err := listHistory(ctx, token, wanted, from)
		if !fault.Is(err, mailboxes.CodeNotFound) {
			return found, err
		}
	case phase != nil && *phase == phaseInitial:
		return listAll(ctx, token, wanted, from)
	}
	return listAll(ctx, token, wanted, cursor{})
}

func decoded(raw string) []byte {
	raw = strings.Map(func(letter rune) rune {
		if letter == '=' || unicode.IsSpace(letter) {
			return -1
		}
		return letter
	}, raw)
	content, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil
	}
	return content
}

func fetchMessage(ctx context.Context, token, id string) (*mailboxes.Fetched, error) {
	found, err := fetch[message](ctx, token, "/messages/"+id, oauth.Parameter{Name: "format", Value: "raw"})
	if fault.Is(err, mailboxes.CodeNotFound) {
		return nil, nil
	}
	if err != nil || found.skipped() {
		return nil, err
	}
	email := mailboxes.Parse(decoded(found.Raw))
	if email == nil {
		slog.Warn("a Gmail message could not be read")
		return nil, nil
	}
	email.ProviderID, email.SentByAccount = &id, slices.Contains(found.Labels, "SENT")
	if milliseconds, err := strconv.ParseInt(found.Received, 10, 64); err == nil && email.Date == nil {
		received := time.UnixMilli(milliseconds).UTC()
		email.Date = &received
	}
	return email, nil
}

func page(ctx context.Context, token string, wanted *mailboxes.Sync) (*mailboxes.Batch, error) {
	found, err := list(ctx, token, wanted)
	if err != nil {
		return nil, err
	}
	messages, err := mailboxes.FetchEach(ctx, found.ids, func(ctx context.Context, id string) (*mailboxes.Fetched, error) { return fetchMessage(ctx, token, id) })
	return &mailboxes.Batch{Messages: messages, Cursor: found.next, More: found.more}, err
}

func threadOf(ctx context.Context, token, messageID string) *string {
	found, err := fetch[mailPage](ctx, token, "/messages",
		oauth.Parameter{Name: "q", Value: "rfc822msgid:" + messageID}, oauth.Parameter{Name: "maxResults", Value: "1"}, oauth.Parameter{Name: "includeSpamTrash", Value: "true"})
	if err != nil || len(found.Messages) == 0 {
		return nil
	}
	return found.Messages[0].ThreadID
}

func send(ctx context.Context, token string, raw []byte, inReplyTo string) (*string, error) {
	outgoing := struct {
		Raw      string  `json:"raw"`
		ThreadID *string `json:"threadId,omitempty"`
	}{Raw: base64.URLEncoding.EncodeToString(raw)}
	if inReplyTo != "" {
		outgoing.ThreadID = threadOf(ctx, token, inReplyTo)
	}
	content, err := json.Marshal(outgoing)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequest(http.MethodPost, gmailURL+"/messages/send", bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	sent, err := mailboxes.FetchJSON[message](ctx, token, request)
	if err != nil || sent.ID == "" {
		return nil, err
	}
	return &sent.ID, nil
}

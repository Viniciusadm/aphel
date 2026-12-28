package microsoft

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"aphel/contracts/mailboxes"
	"aphel/contracts/remote_calendar"
	"aphel/contracts/work_account"
	"aphel/fault"
	"aphel/oauth"
)

const (
	inbox           = "inbox"
	sentFolder      = "sentitems"
	largestPage     = 100
	mostFolderPages = 20
)

type folderState struct {
	Link  *string `json:"link"`
	Delta bool    `json:"delta"`
}

type mailItem struct {
	ID      string `json:"id"`
	Removed any    `json:"@removed"`
}

type mailPage struct {
	Items []mailItem `json:"value"`
	Next  string     `json:"@odata.nextLink"`
	Delta string     `json:"@odata.deltaLink"`
}

func apiFailed(message string) error {
	return fault.New(fault.Validation, mailboxes.CodeAPIFailed, message)
}

func profile(ctx context.Context, token string) (*work_account.Profile, error) {
	request, err := http.NewRequest(http.MethodGet, graphURL+"/me?"+oauth.EncodeParameters([]oauth.Parameter{{Name: "$select", Value: "mail,userPrincipalName,displayName"}}), http.NoBody)
	if err != nil {
		return nil, err
	}
	found, err := mailboxes.FetchJSON[struct {
		Mail string `json:"mail"`
		User string `json:"userPrincipalName"`
		Name string `json:"displayName"`
	}](ctx, token, request)
	if err != nil {
		return nil, err
	}
	address := cmp.Or(found.Mail, found.User)
	if !strings.Contains(address, "@") {
		return nil, apiFailed("Microsoft Graph answered without a mailbox address")
	}
	known := &work_account.Profile{Address: strings.ToLower(address)}
	if found.Name != "" {
		known.Name = &found.Name
	}
	return known, nil
}

func initialLink(folder string, wanted *mailboxes.Sync) string {
	return graphURL + "/me/mailFolders/" + folder + "/messages/delta?$select=id&$filter=" + oauth.Segment("receivedDateTime ge "+remote_calendar.Instant(wanted.Since))
}

func deltaPage(ctx context.Context, token, link string, size int) (page mailPage, err error) {
	request, err := http.NewRequest(http.MethodGet, link, http.NoBody)
	if err != nil {
		return page, err
	}
	request.Header.Set("Prefer", "odata.maxpagesize="+strconv.Itoa(size))
	return mailboxes.FetchJSON[mailPage](ctx, token, request)
}

func folderPage(ctx context.Context, token, folder string, state folderState, wanted *mailboxes.Sync, budget int) (folderState, []string, error) {
	link, resumed, ids := "", state.Link != nil && trusted(*state.Link), []string{}
	if link = initialLink(folder, wanted); resumed {
		link = *state.Link
	}
	for range mostFolderPages {
		page, err := deltaPage(ctx, token, link, min(budget, largestPage))
		if fault.Is(err, mailboxes.CodeCursorExpired) && resumed {
			resumed, link = false, initialLink(folder, wanted)
			continue
		}
		if err != nil {
			return state, nil, err
		}
		for _, item := range page.Items {
			if item.Removed == nil && item.ID != "" {
				ids = append(ids, item.ID)
			}
		}
		switch {
		case trusted(page.Next):
			if link = page.Next; len(ids) >= budget {
				return folderState{Link: &link}, ids, nil
			}
		case trusted(page.Delta):
			return folderState{Link: &page.Delta, Delta: true}, ids, nil
		default:
			return state, nil, apiFailed("Microsoft Graph answered a delta page without a continuation link")
		}
	}
	return folderState{Link: &link}, ids, nil
}

func fetchMessage(ctx context.Context, token, id string, sent bool) (*mailboxes.Fetched, error) {
	request, err := http.NewRequest(http.MethodGet, graphURL+"/me/messages/"+oauth.Segment(id)+"/$value", http.NoBody)
	if err != nil {
		return nil, err
	}
	raw, err := mailboxes.Fetch(ctx, token, request)
	if fault.Is(err, mailboxes.CodeNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	email := mailboxes.Parse(raw)
	if email == nil {
		slog.Warn("an Outlook message could not be read")
		return nil, nil
	}
	email.ProviderID, email.SentByAccount = &id, sent
	return email, nil
}

func page(ctx context.Context, token string, wanted *mailboxes.Sync) (*mailboxes.Batch, error) {
	previous := map[string]folderState{}
	if len(wanted.Cursor) > 0 && json.Unmarshal(wanted.Cursor, &previous) != nil {
		previous = map[string]folderState{}
	}
	budget, cursor, batch := max(wanted.Limit, 1), map[string]folderState{}, &mailboxes.Batch{}
	for _, folder := range []string{inbox, sentFolder} {
		if budget <= 0 {
			batch.More, cursor[folder] = true, previous[folder]
			continue
		}
		state, ids, err := folderPage(ctx, token, folder, previous[folder], wanted, budget)
		if err != nil {
			return nil, err
		}
		messages, err := mailboxes.FetchEach(ctx, ids, func(ctx context.Context, id string) (*mailboxes.Fetched, error) {
			return fetchMessage(ctx, token, id, folder == sentFolder)
		})
		if err != nil {
			return nil, err
		}
		budget -= len(ids)
		batch.More, cursor[folder], batch.Messages = batch.More || !state.Delta, state, append(batch.Messages, messages...)
	}
	batch.Cursor = cursor
	return batch, nil
}

func send(ctx context.Context, token string, raw []byte, _ string) (*string, error) {
	request, err := http.NewRequest(http.MethodPost, graphURL+"/me/sendMail", strings.NewReader(base64.StdEncoding.EncodeToString(raw)))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "text/plain")
	_, err = mailboxes.Fetch(ctx, token, request)
	return nil, err
}

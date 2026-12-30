package email

import (
	"context"
	"encoding/json"
	"net/url"

	"aphel/contracts/mailboxes"
	"aphel/database"
	"aphel/fault"
	"aphel/payload"
	"aphel/secrets"
	"aphel/tenant"
)

func accountOf(ctx context.Context, mailbox *Mailbox) (*mailboxes.Provider, *mailboxes.Account, error) {
	provider, err := mailboxes.Require(ctx, mailbox.Provider)
	if err != nil {
		return nil, nil, err
	}
	credentials, err := storedCredentials(ctx, mailbox.ID)
	return provider, &mailboxes.Account{
		MailboxID: mailbox.ID, UserID: mailbox.ownerID, Address: mailbox.Address, Settings: mailbox.Settings, Credentials: credentials,
		Persist: func(ctx context.Context, fresh mailboxes.Credentials) error {
			return keepCredentials(ctx, mailbox.ID, fresh)
		},
	}, err
}

func storedCredentials(ctx context.Context, mailboxID string) (mailboxes.Credentials, error) {
	stored, err := secrets.Reveal(ctx, secretOf(mailboxID))
	credentials := mailboxes.Credentials{}
	if err != nil || stored == nil {
		return credentials, err
	}
	if json.Unmarshal([]byte(*stored), &credentials) != nil {
		return nil, fault.New(fault.Internal, "", "the stored mailbox credentials are not readable")
	}
	return credentials, nil
}

func storeCredentials(ctx context.Context, tx *database.Tx, mailboxID string, credentials mailboxes.Credentials) error {
	if credentials == nil {
		credentials = mailboxes.Credentials{}
	}
	written, err := payload.Encode(credentials)
	if err != nil {
		return err
	}
	return secrets.Store(ctx, tx, secretOf(mailboxID), string(written))
}

func keepCredentials(ctx context.Context, mailboxID string, credentials mailboxes.Credentials) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return storeCredentials(ctx, tx, mailboxID, credentials)
	})
}

func accountPage(query string, value string) string {
	return mailboxes.Page + "?" + query + "=" + url.QueryEscape(value)
}

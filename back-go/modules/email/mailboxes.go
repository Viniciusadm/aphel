package email

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/email"
	"aphel/contracts/mailboxes"
	"aphel/contracts/reference_cleanup"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
	"aphel/payload"
	"aphel/secrets"
	"aphel/tenant"
)

const (
	codeMailboxMissing      = "mailbox_not_found"
	codeAlreadyConnected    = "mailbox_already_connected"
	codeAddressMismatch     = "mailbox_address_mismatch"
	codeMailboxDisconnected = "mailbox_disconnected"

	eventConnected    = "mailbox.connected"
	eventChanged      = "mailbox.updated"
	eventDisconnected = "mailbox.disconnected"

	mailboxType       = "email.mailbox"
	secretOwner       = "mailbox"
	credentialsSecret = "credentials"
	credentialsField  = "credentials"

	longestName    = 200
	longestReason  = 500
	invalidMailbox = "invalid mailbox"
)

type State string

const (
	active       State = "active"
	syncing      State = "syncing"
	broken       State = "error"
	disconnected State = "disconnected"
)

type identity struct {
	Provider    string             `json:"provider"`
	Address     string             `json:"address"`
	DisplayName *string            `json:"display_name"`
	Settings    mailboxes.Settings `json:"settings"`
	HistoryDays int                `json:"history_days"`
	Visibility  Visibility         `json:"default_visibility"`
}

type Mailbox struct {
	identity
	ID            string        `json:"id"`
	ProviderLabel string        `json:"provider_label"`
	Status        State         `json:"status"`
	StatusReason  *string       `json:"status_reason"`
	Configured    bool          `json:"credentials_configured"`
	LastSyncedAt  *clock.Moment `json:"last_synced_at"`
	SyncStartedAt *clock.Moment `json:"sync_started_at"`
	CreatedAt     clock.Moment  `json:"created_at"`
	UpdatedAt     clock.Moment  `json:"updated_at"`

	ownerID string
	cursor  json.RawMessage
}

type ConnectRequest struct {
	Provider    string                `json:"provider"`
	DisplayName *string               `json:"display_name"`
	HistoryDays *uint32               `json:"history_days"`
	Visibility  *string               `json:"default_visibility"`
	Settings    any                   `json:"settings,default"`
	Credentials mailboxes.Credentials `json:"credentials,default"`
}

type ChangeRequest struct {
	DisplayName payload.Optional[string] `json:"display_name"`
	HistoryDays *uint32                  `json:"history_days"`
	Visibility  *string                  `json:"default_visibility"`
	Settings    any                      `json:"settings,default"`
	Credentials *mailboxes.Credentials   `json:"credentials"`
}

type ProviderInfo struct {
	Key        string               `json:"key"`
	Label      string               `json:"label"`
	Connection mailboxes.Connection `json:"connection"`
}

func noMailbox() error { return fault.New(fault.NotFound, codeMailboxMissing, "mailbox was not found") }

func secretOf(mailboxID string) secrets.Key {
	return secrets.Key{OwnerType: secretOwner, OwnerID: mailboxID, Name: credentialsSecret}
}

func publicSettings(settings mailboxes.Settings) mailboxes.Settings {
	shown := mailboxes.Settings{}
	for key, value := range settings {
		if name := strings.ToLower(key); !containsAny(name, "password", "secret", "token", "credential") {
			shown[key] = value
		}
	}
	return shown
}

func containsAny(text string, marks ...string) bool {
	for _, mark := range marks {
		if strings.Contains(text, mark) {
			return true
		}
	}
	return false
}

func tidyDisplayName(written *string, problems *fault.Problems) *string {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil
	}
	name := strings.TrimSpace(*written)
	if utf8.RuneCountInString(name) > longestName {
		problems.Check("display_name", "must have at most 200 characters")
	}
	return &name
}

func checkVisibility(written string, problems *fault.Problems) Visibility {
	chosen, known := parseVisibility(written)
	if !known {
		problems.Check("default_visibility", "must be private, metadata or shared")
	}
	return chosen
}

func checkHistory(field string, days uint32, problems *fault.Problems) int {
	if days == 0 || days > longestHistory {
		problems.Check(field, "must be between 1 and 3650")
	}
	return int(days)
}

func readSettings(written any, problems *fault.Problems) mailboxes.Settings {
	settings, valid := written.(map[string]any)
	if written != nil && !valid {
		problems.Check("settings", "must be an object")
	}
	if settings == nil {
		settings = map[string]any{}
	}
	return settings
}

func providerInfos(ctx context.Context) ([]ProviderInfo, error) {
	known, err := module.Extensions[*mailboxes.Provider](ctx)
	shown := make([]ProviderInfo, len(known))
	for index, provider := range known {
		shown[index] = ProviderInfo{Key: provider.Key, Label: provider.Label, Connection: provider.Connection}
	}
	return shown, err
}

func listMailboxes(ctx context.Context) ([]*Mailbox, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := mailboxesOf(ctx, scope.UserID)
	if err != nil {
		return nil, err
	}
	return append([]*Mailbox{}, found...), describe(ctx, found...)
}

func getMailbox(ctx context.Context, id string) (*Mailbox, error) {
	found, err := owned(ctx, id)
	if err != nil {
		return nil, err
	}
	return found, describe(ctx, found)
}

func owned(ctx context.Context, written string) (*Mailbox, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, noMailbox()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := findMailbox(ctx, id)
	if err == nil && (found == nil || found.ownerID != scope.UserID) {
		err = noMailbox()
	}
	return found, err
}

func describe(ctx context.Context, shown ...*Mailbox) error {
	if len(shown) == 0 {
		return nil
	}
	ids := make([]string, len(shown))
	for index, mailbox := range shown {
		ids[index] = mailbox.ID
	}
	configured, err := secrets.Configured(ctx, secretOwner, ids...)
	if err != nil {
		return err
	}
	providers, err := module.Extensions[*mailboxes.Provider](ctx)
	if err != nil {
		return err
	}
	for _, mailbox := range shown {
		mailbox.ProviderLabel, mailbox.Settings = mailbox.Provider, publicSettings(mailbox.Settings)
		for _, provider := range providers {
			if provider.Key == mailbox.Provider {
				mailbox.ProviderLabel = provider.Label
			}
		}
		for _, key := range configured {
			mailbox.Configured = mailbox.Configured || key == secretOf(mailbox.ID)
		}
	}
	return nil
}

func connectMailbox(ctx context.Context, request ConnectRequest) (*Mailbox, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	provider, err := mailboxes.Require(ctx, strings.TrimSpace(request.Provider))
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	added := &Mailbox{ID: clock.NewID(), ownerID: scope.UserID, identity: identity{Provider: provider.Key, Visibility: metadata}}
	added.DisplayName = tidyDisplayName(request.DisplayName, &problems)
	if request.Visibility != nil {
		added.Visibility = checkVisibility(*request.Visibility, &problems)
	}
	if request.HistoryDays != nil {
		added.HistoryDays = checkHistory("history_days", *request.HistoryDays, &problems)
	} else {
		capture, err := captureSettings(ctx)
		if err != nil {
			return nil, err
		}
		added.HistoryDays = capture.HistoryDays
	}
	settings := readSettings(request.Settings, &problems)
	if err := problems.Failure(invalidMailbox); err != nil {
		return nil, err
	}
	connected, err := provider.Connect(ctx, &mailboxes.Request{UserID: scope.UserID, Settings: settings, Credentials: request.Credentials})
	if err != nil {
		return nil, err
	}
	if err := connectAs(ctx, added, connected); err != nil {
		return nil, err
	}
	return getMailbox(ctx, added.ID)
}

func connectAs(ctx context.Context, added *Mailbox, connected *mailboxes.Connected) error {
	address, problem := contract.NormalizeAddress(connected.Address)
	if problem != "" {
		return mailboxes.Fail(mailboxes.Rejected, "the provider returned an invalid address: %s", problem)
	}
	taken, err := mailboxWithAddress(ctx, added.ownerID, address)
	if err != nil {
		return err
	}
	if taken != nil {
		return fault.New(fault.Conflict, codeAlreadyConnected, "this mailbox is already connected")
	}
	added.Address, added.DisplayName = address, cmp.Or(added.DisplayName, connected.Name)
	added.Settings = publicSettings(connected.Settings)
	changes, err := change.Between(nil, added.identity)
	if err != nil {
		return err
	}
	return changeMailbox(ctx, eventConnected, added, append(changes, change.Redacted(credentialsField)), func(ctx context.Context, tx *database.Tx) error {
		if err := insertMailbox(ctx, tx, added, clock.Now()); err != nil {
			return err
		}
		if err := storeCredentials(ctx, tx, added.ID, connected.Credentials); err != nil {
			return err
		}
		_, err := jobs.Enqueue(ctx, tx, syncJobOf(added.ID, added.ownerID))
		return err
	})
}

func changeMailbox(ctx context.Context, event string, mailbox *Mailbox, changes []change.Field, apply func(ctx context.Context, tx *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := apply(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: mailboxType, ID: mailbox.ID}, Type: event, Changes: changes,
			Payload: map[string]any{"mailbox_id": mailbox.ID, "owner_id": scope.UserID, "provider": mailbox.Provider},
		})
	})
}

func updateMailbox(ctx context.Context, id string, request ChangeRequest) (*Mailbox, error) {
	current, err := owned(ctx, id)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	next := *current
	if request.DisplayName.Set {
		next.DisplayName = tidyDisplayName(request.DisplayName.Value, &problems)
	}
	if request.Visibility != nil {
		next.Visibility = checkVisibility(*request.Visibility, &problems)
	}
	if request.HistoryDays != nil {
		next.HistoryDays = checkHistory("history_days", *request.HistoryDays, &problems)
	}
	settings := readSettings(request.Settings, &problems)
	if err := problems.Failure(invalidMailbox); err != nil {
		return nil, err
	}
	var credentials mailboxes.Credentials
	if request.Settings != nil || request.Credentials != nil {
		var written mailboxes.Credentials
		if request.Credentials != nil {
			written = *request.Credentials
		}
		if credentials, err = reconnect(ctx, &next, settings, written); err != nil {
			return nil, err
		}
	}
	before := current.identity
	before.Settings = publicSettings(before.Settings)
	after := next.identity
	after.Settings = publicSettings(after.Settings)
	changes, err := change.Between(before, after)
	if err != nil {
		return nil, err
	}
	if credentials != nil {
		changes = append(changes, change.Redacted(credentialsField))
	}
	if len(changes) == 0 {
		return current, describe(ctx, current)
	}
	err = changeMailbox(ctx, eventChanged, current, changes, func(ctx context.Context, tx *database.Tx) error {
		if err := saveMailbox(ctx, tx, &next, clock.Now(), credentials != nil); err != nil || credentials == nil {
			return err
		}
		return storeCredentials(ctx, tx, current.ID, credentials)
	})
	if err != nil {
		return nil, err
	}
	return getMailbox(ctx, id)
}

func reconnect(ctx context.Context, mailbox *Mailbox, settings mailboxes.Settings, written mailboxes.Credentials) (mailboxes.Credentials, error) {
	provider, err := mailboxes.Require(ctx, mailbox.Provider)
	if err != nil {
		return nil, err
	}
	stored, err := storedCredentials(ctx, mailbox.ID)
	if err != nil {
		return nil, err
	}
	merged := maps.Clone(mailbox.Settings)
	if merged == nil {
		merged = mailboxes.Settings{}
	}
	maps.Copy(stored, written)
	maps.Copy(merged, settings)
	connected, err := provider.Connect(ctx, &mailboxes.Request{UserID: mailbox.ownerID, Settings: merged, Credentials: stored})
	if err != nil {
		return nil, err
	}
	if address, _ := contract.NormalizeAddress(connected.Address); address != mailbox.Address {
		return nil, fault.New(fault.Validation, codeAddressMismatch, "the new settings belong to a different mailbox address")
	}
	mailbox.Settings = publicSettings(connected.Settings)
	if connected.Credentials == nil {
		return mailboxes.Credentials{}, nil
	}
	return connected.Credentials, nil
}

func testMailbox(ctx context.Context, id string) (*Mailbox, error) {
	mailbox, err := owned(ctx, id)
	if err != nil {
		return nil, err
	}
	provider, account, err := accountOf(ctx, mailbox)
	if err != nil {
		return nil, err
	}
	refreshed, failure := provider.Test(ctx, account)
	if failure != nil {
		if err := saveState(ctx, mailbox.ID, broken, statusReason(failure)); err != nil {
			return nil, err
		}
		return nil, failure
	}
	if refreshed != nil {
		if err := keepCredentials(ctx, mailbox.ID, refreshed); err != nil {
			return nil, err
		}
	}
	if err := markHealthy(ctx, mailbox.ID); err != nil {
		return nil, err
	}
	return getMailbox(ctx, id)
}

func markHealthy(ctx context.Context, id string) error {
	if err := clearFailure(ctx, id); err != nil {
		return err
	}
	return saveState(ctx, id, active, nil)
}

func statusReason(err error) *string {
	reason := firstRunes(err.Error(), longestReason)
	return &reason
}

func requestSync(ctx context.Context, id string) error {
	mailbox, err := owned(ctx, id)
	if err != nil {
		return err
	}
	if mailbox.Status == disconnected {
		return fault.New(fault.Conflict, codeMailboxDisconnected, "the mailbox is disconnected")
	}
	if err := clearFailure(ctx, mailbox.ID); err != nil {
		return err
	}
	_, err = jobs.EnqueueNow(ctx, syncJobOf(mailbox.ID, mailbox.ownerID))
	return err
}

func disconnectMailbox(ctx context.Context, id string) error {
	mailbox, err := owned(ctx, id)
	if err != nil {
		return err
	}
	kept, err := filesOfMailbox(ctx, mailbox.ID)
	if err != nil {
		return err
	}
	mailbox.Settings = publicSettings(mailbox.Settings)
	changes, err := change.Between(mailbox.identity, nil)
	if err != nil {
		return err
	}
	return changeMailbox(ctx, eventDisconnected, mailbox, append(changes, change.Redacted(credentialsField)), func(ctx context.Context, tx *database.Tx) error {
		removed, err := deleteMailbox(ctx, tx, mailbox.ID)
		if err == nil && !removed {
			err = noMailbox()
		}
		if err != nil {
			return err
		}
		if err := cleanup.Removed(ctx, tx, mailboxType, mailbox.ID); err != nil {
			return err
		}
		if err := secrets.RemoveOwner(ctx, tx, secretOwner, mailbox.ID); err != nil {
			return err
		}
		return files.DeleteUnreferenced(ctx, tx, kept)
	})
}

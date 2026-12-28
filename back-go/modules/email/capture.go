package email

import (
	"cmp"
	"context"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/email"
	"aphel/contracts/party"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
)

const (
	codeBlockMissing = "email_block_not_found"
	codeBlockExists  = "email_block_exists"

	eventCaptureChanged = "email_capture_settings.updated"

	blockedDomain  = "domain"
	blockedAddress = "address"
	invalidBlock   = "invalid blocklist entry"
	longestDomain  = 253
)

type CaptureSettings struct {
	CreateContacts  bool `json:"create_contacts"`
	CreateCompanies bool `json:"create_companies"`
	LinkOpenDeals   bool `json:"link_open_deals"`
	HistoryDays     int  `json:"initial_history_days"`
}

type CaptureChanges struct {
	CreateContacts  *bool   `json:"create_contacts"`
	CreateCompanies *bool   `json:"create_companies"`
	LinkOpenDeals   *bool   `json:"link_open_deals"`
	HistoryDays     *uint32 `json:"initial_history_days"`
}

func showCapture(ctx context.Context) (*CaptureSettings, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return captureSettings(ctx)
}

func updateCapture(ctx context.Context, request CaptureChanges) (*CaptureSettings, error) {
	current, err := showCapture(ctx)
	if err != nil {
		return nil, err
	}
	next := *current
	for target, value := range map[*bool]*bool{&next.CreateContacts: request.CreateContacts, &next.CreateCompanies: request.CreateCompanies, &next.LinkOpenDeals: request.LinkOpenDeals} {
		if value != nil {
			*target = *value
		}
	}
	if request.HistoryDays != nil {
		var problems fault.Problems
		next.HistoryDays = checkHistory("initial_history_days", *request.HistoryDays, &problems)
		if err := problems.Failure("invalid capture settings"); err != nil {
			return nil, err
		}
	}
	changes, err := change.Between(current, next)
	if err != nil {
		return nil, err
	}
	return &next, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveCapture(ctx, tx, &next); err != nil {
			return err
		}
		return announce(ctx, tx, eventCaptureChanged, next, nil, changes)
	})
}

type Block struct {
	ID        string       `json:"id" db:"id,key"`
	Kind      string       `json:"kind" db:"kind,audit"`
	Value     string       `json:"value" db:"value,audit"`
	Reason    *string      `json:"reason" db:"reason,audit"`
	CreatedBy *string      `json:"-" db:"created_by"`
	CreatedAt clock.Moment `json:"created_at" db:"created_at"`
}

type BlockRequest struct {
	Kind   string  `json:"kind"`
	Value  string  `json:"value"`
	Reason *string `json:"reason"`
}

var blocks = &crud.Resource[Block]{
	Table: blocklist, Type: "email.email_block", Event: "email_blocklist",
	Payload: func(block *Block) any { return map[string]any{"kind": block.Kind} },
}

func tidyDomain(written string) (domain, problem string) {
	domain = strings.ToLower(strings.TrimRight(strings.TrimLeft(strings.TrimLeft(strings.TrimSpace(written), "@"), "."), "."))
	switch {
	case domain == "":
		return "", "must not be empty"
	case len(domain) > longestDomain || !strings.Contains(domain, ".") || strings.Contains(domain, "..") || strings.ContainsFunc(domain, notInDomain):
		return "", "must be a valid domain, e.g. example.com"
	}
	return domain, ""
}

func notInDomain(letter rune) bool {
	return !(letter >= 'a' && letter <= 'z' || letter >= '0' && letter <= '9' || letter == '.' || letter == '-')
}

func tidyReason(written *string, problems *fault.Problems) *string {
	reason := optional(trimmed(written))
	if reason != nil && utf8.RuneCountInString(*reason) > longestReason {
		problems.Check("reason", "must have at most 500 characters")
	}
	return reason
}

func listBlocks(ctx context.Context) ([]Block, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	found, err := everyBlock(ctx)
	return append([]Block{}, found...), err
}

func addBlock(ctx context.Context, request BlockRequest) (*Block, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(access.SettingsManage); err != nil {
		return nil, err
	}
	var problems fault.Problems
	var problem string
	added := &Block{ID: clock.NewID(), Kind: strings.TrimSpace(request.Kind), CreatedBy: &scope.UserID}
	switch added.Kind {
	case blockedDomain:
		added.Value, problem = tidyDomain(request.Value)
	case blockedAddress:
		added.Value, problem = contract.NormalizeAddress(request.Value)
	default:
		problems.Check("kind", "must be domain or address")
	}
	problems.Check("value", problem)
	if utf8.RuneCountInString(request.Value) > contract.LongestAddress {
		problems.Check("value", "must have at most 320 characters")
	}
	added.Reason = tidyReason(request.Reason, &problems)
	if err := problems.Failure(invalidBlock); err != nil {
		return nil, err
	}
	taken, err := blockOf(ctx, added.Kind, added.Value)
	if err != nil {
		return nil, err
	}
	if taken != nil {
		return nil, fault.New(fault.Conflict, codeBlockExists, "this entry is already in the blocklist")
	}
	blocks.Table.Touch(added, clock.Now(), true)
	return added, blocks.Act(ctx, "added", added, blocks.Table.Changes(nil, added), blocks.Table.Insert)
}

func removeBlock(ctx context.Context, written string) error {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return err
	}
	missing := fault.New(fault.NotFound, codeBlockMissing, "blocklist entry was not found")
	id, valid := clock.ParseID(written)
	if !valid {
		return missing
	}
	found, err := findBlock(ctx, id)
	if err != nil {
		return err
	}
	if found == nil {
		return missing
	}
	return blocks.Act(ctx, "removed", found, blocks.Table.Changes(found, nil), blocks.Table.Delete)
}

type outsiders struct {
	internal, blocked map[string]bool
}

func outsidersOf(own []string, blocked []Block) *outsiders {
	known := &outsiders{map[string]bool{}, map[string]bool{}}
	for _, written := range own {
		address, problem := contract.NormalizeAddress(written)
		if problem != "" {
			continue
		}
		known.internal[address] = true
		if domain := domainOf(address); !party.PersonalDomain(domain) {
			known.internal["@"+domain] = true
		}
	}
	for index := range blocked {
		mark := ""
		if blocked[index].Kind == blockedDomain {
			mark = "@"
		}
		known.blocked[mark+blocked[index].Value] = true
	}
	return known
}

func listed(known map[string]bool, address string) bool {
	if known[address] {
		return true
	}
	for domain := domainOf(address); strings.Contains(domain, "."); {
		if known["@"+domain] {
			return true
		}
		_, domain, _ = strings.Cut(domain, ".")
	}
	return false
}

func (o *outsiders) has(address string) bool {
	return !listed(o.internal, address) && !listed(o.blocked, address)
}

func companyName(domain string) string {
	labels := strings.FieldsFunc(domain, func(letter rune) bool { return letter == '.' })
	name := domain
	for _, label := range labels {
		if label != "www" {
			name = label
			break
		}
	}
	first, size := utf8.DecodeRuneInString(name)
	return strings.ToUpper(string(first)) + name[size:]
}

func personName(name *string, address string) (first string, last *string) {
	written := strings.TrimSpace(strings.Trim(trimmed(name), `"`))
	if written == "" || strings.Contains(written, "@") {
		local, _, _ := strings.Cut(address, "@")
		return cmp.Or(local, address), nil
	}
	parts := strings.Fields(written)
	if len(parts) == 1 {
		return written, nil
	}
	rest := strings.TrimSpace(written[len(parts[0]):])
	return parts[0], &rest
}

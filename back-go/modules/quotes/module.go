package quotes

import (
	"aphel/access"
	"aphel/change"
	"aphel/contracts/crm"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
)

var Module = module.Module{
	Key:         "quotes",
	Name:        "Quotes",
	Description: "Quotes of deals: versions, items, discounts and taxes, approval, sending, the signed public page and acceptance",
	Requires:    []string{"documents", "workflow", "deals"},
	After:       []string{"pricing"},
	Entities:    []*record.Entity{entity},
	Tables:      []string{quotesTable, "quote_counters", "quote_items", "quote_settings"},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{syncJob: syncDeal, expireJob: expireAll},
	Schedules:   []jobs.Schedule{{Kind: expireJob, Cron: "0 7 * * * *", MaxAttempts: 1}},
	Consumers:   []outbox.Consumer{approvalConsumer},
	Permissions: permissions(),
	Public:      publicEvents(),
	Extensions:  append(append([]any{module.PublicPath("quote"), settling, purged, source}, forwardedAcceptance()...), operations...),
	Migrations: []module.Migration{
		{Version: 1, Description: "create quotes", File: "0001_create_quotes.sql"},
		{Version: 2, Description: "add quote accepted_by", File: "0002_add_quote_accepted_by.sql"},
	},
}

func permissions() []access.Definition {
	declared := []access.Definition{}
	for _, permission := range []access.Permission{crm.ReadQuotes, crm.CreateQuotes, crm.UpdateQuotes, crm.DeleteQuotes, crm.SendQuotes} {
		declared = append(declared, access.Definition{Permission: permission, RecordScoped: true, Roles: []string{"admin", "manager", "member"}})
	}
	return declared
}

func publicEvents() []change.PublicEvent {
	resource := change.PublicResource{Key: kind, Schema: "QuoteDetailResponse"}
	event := func(name, description string) change.PublicEvent {
		return change.PublicEvent{Type: name, Resource: resource, Description: description}
	}
	return []change.PublicEvent{
		event("quote.created", "A quote was created for a deal"),
		{Type: "quote.updated", Resource: resource, Description: "Fields or items of a quote changed", Previous: &change.Previous{Changes: true}},
		{Type: "quote.deleted", Resource: resource, Description: "A quote version was deleted", Deleted: true},
		event("quote.version_created", "A new version of a quote was created from the current one"),
		event("quote.submitted", "A quote was sent for approval"),
		event("quote.approved", "A quote was approved"),
		event("quote.returned_to_draft", "An approval of the quote was rejected or cancelled and it went back to draft"),
		event("quote.sent", "A quote was sent to the customer by e-mail with its public link"),
		event("quote.viewed", "The customer opened the public link of the quote for the first time"),
		event(acceptedEvent, "The quote was accepted: by the customer through its public link, or recorded manually by a user (`manual: true`)"),
		event("quote.rejected", "The customer rejected the quote through its public link"),
		event("quote.expired", "A sent quote passed its validity date"),
		event("quote.deal_synced", "The deal received the items and the amount of the accepted quote"),
		event("quote.deal_sync_failed", "The deal could not be fully updated after the quote was accepted"),
	}
}

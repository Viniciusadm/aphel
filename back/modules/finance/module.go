package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/configuration"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
	"aphel/text"
)

var Module = module.Module{
	Key:  key,
	Name: "Finance",
	Description: "Receivables and payables of any company or person, with full or partial payments, recurring billing from company fields (the monthly fee and due day), " +
		"overdue notices to automations, totals per month, bank slip and Pix charges through billing plugins, and the company's charges in the customer area",
	Permissions: []access.Definition{{Permission: read, Roles: []string{"admin", "manager"}}, {Permission: manage, Roles: []string{"admin"}}},
	Entities:    []*record.Entity{accounts(), categories(), plans(), entries(), payments()},
	Tables:      []string{accountsTable, categoriesTable, plansTable, entriesTable, paymentsTable},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{dailyJob: daily},
	Schedules:   []jobs.Schedule{{Kind: dailyJob, Cron: "0 30 6 * * *", MaxAttempts: 1}},
	Public:      publicEvents(),
	Lifecycle: module.Lifecycle{Export: func(context.Context) (any, error) {
		return map[string]string{"records": "exported through the generic record export"}, nil
	}},
	Extensions: append([]any{
		checking, filling, configuration.Section(section), receivables, islands,
		module.Handle(recordPayment, module.Spec{
			Description: "Register a full or partial payment of a finance entry (finance.manage): { entry_id, amount, paid_on?, method?: pix|boleto|transfer|cash|card|other, notes? } -> { entry_id, paid_amount, status }",
			Effect:      module.Writes,
		}, paymentReported),
		module.Handle(reportCharge, module.Spec{
			Description: "Report that a charge created by a billing plugin was paid; only the plugin that contributes the provider may call it, idempotent by event_id: { reference, amount, paid_on?, method?, event_id? } -> { entry_id, paid_amount, status }",
			Effect:      module.Writes,
		}, chargePaid),
	}, triggers()...),
	Migrations: []module.Migration{{Version: 1, Description: "create finance", File: "0001_create_finance.sql"}},
}

var (
	recordPayment = module.Operation[reportedPayment, *standing]{Key: "finance.record_payment"}
	reportCharge  = module.Operation[reportedCharge, *standing]{Key: "finance.charge_paid"}
)

type reportedPayment struct {
	EntryID string     `json:"entry_id"`
	Amount  float64    `json:"amount"`
	PaidOn  *clock.Day `json:"paid_on"`
	Method  string     `json:"method,default"`
	Notes   *string    `json:"notes"`
}

func (r *reportedPayment) Defaults() { r.Method = otherMethod }

func paymentReported(ctx context.Context, input reportedPayment) (*standing, error) {
	id, valid := clock.ParseID(input.EntryID)
	if !valid {
		return nil, entryMissing()
	}
	return receive(ctx, id, receipt{amount: input.Amount, paidOn: input.PaidOn, method: input.Method, notes: input.Notes})
}

type PaymentRequest struct {
	Amount    float64    `json:"amount"`
	PaidOn    *clock.Day `json:"paid_on"`
	AccountID *string    `json:"account_id"`
	Method    string     `json:"method"`
	Notes     *string    `json:"notes"`
}

type ChargeRequest struct {
	Provider *string `json:"provider"`
}

func pay(ctx context.Context, written string, request PaymentRequest) (*standing, error) {
	id, err := identified(written)
	if err != nil {
		return nil, err
	}
	received := receipt{amount: request.Amount, paidOn: request.PaidOn, method: request.Method}
	if request.AccountID != nil && strings.TrimSpace(*request.AccountID) != "" {
		received.accountID = request.AccountID
	}
	if request.Notes != nil {
		received.notes = new(text.Cut(*request.Notes, longestNotes))
	}
	return receive(ctx, id, received)
}

func routes(r *httpapi.Group) {
	const entryID = "entry_id"
	r.Post("/finance/entries/{entry_id}/payments", httpapi.Changing(http.StatusOK, entryID, pay))
	r.Delete("/finance/payments/{payment_id}", httpapi.Finding("payment_id", undo))
	r.Post("/finance/entries/{entry_id}/cancel", httpapi.Finding(entryID, cancel))
	r.Post("/finance/entries/{entry_id}/charge", httpapi.Changing(http.StatusOK, entryID, func(ctx context.Context, id string, request ChargeRequest) (*charge, error) {
		return ask(ctx, id, request.Provider)
	}))
	r.Get("/finance/providers", httpapi.Listing(providers))
	r.Get("/finance/summary", func(w http.ResponseWriter, r *http.Request) error {
		asked, err := httpapi.Query[summaryQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(summarize(r.Context(), &asked))
	})
}

func publicEvents() []change.PublicEvent {
	resource := change.PublicResource{Key: entryType, Payload: true}
	return []change.PublicEvent{
		{Type: eventReceived, Resource: resource, Description: "A full or partial payment was registered on a finance entry"},
		{Type: eventPaid, Resource: resource, Description: "A finance entry was fully paid"},
		{Type: eventOverdue, Resource: resource, Description: "A finance entry passed its due date unpaid"},
		{Type: eventCancel, Resource: resource, Description: "A finance entry was cancelled"},
		{Type: eventReverted, Resource: resource, Description: "A payment of a finance entry was reversed"},
	}
}

func trigger(event, label, description string) *automation.Trigger {
	declared := automation.OnRecordEvent(event, label, description, func(*record.Entity) bool { return true })
	declared.Candidates = func(_ context.Context, happened *change.Event) ([]automation.Candidate, error) {
		var parent struct {
			Type string `json:"record_type"`
			ID   string `json:"record_id"`
		}
		if json.Unmarshal(happened.Payload, &parent) == nil {
			if id, valid := clock.ParseID(parent.ID); valid && parent.Type != "" {
				return automation.Single(event, happened, change.Ref{Type: parent.Type, ID: id}), nil
			}
		}
		if happened.Record == nil {
			return nil, nil
		}
		return automation.Single(event, happened, *happened.Record), nil
	}
	return declared
}

func triggers() []any {
	return []any{
		trigger(eventOverdue, "Lançamento financeiro atrasado", "Quando um lançamento a receber ou a pagar passa do vencimento sem ser pago"),
		trigger(eventPaid, "Lançamento financeiro pago", "Quando um lançamento fica totalmente pago"),
		trigger(eventReceived, "Pagamento registrado", "Quando um pagamento, total ou parcial, é registrado num lançamento"),
	}
}

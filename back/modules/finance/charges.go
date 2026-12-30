package finance

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/fault"
	"aphel/module"
	"aphel/native"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	providerPoint      = "finance.payment_provider"
	codeNoProvider     = "finance_no_payment_provider"
	codeProviderFailed = "finance_payment_provider_failed"

	longestReference = 128
	longestURL       = 1000
	longestCode      = 2000
)

type charge struct {
	EntryID   string  `json:"entry_id"`
	Provider  string  `json:"provider"`
	Reference string  `json:"reference"`
	URL       *string `json:"url"`
	Code      *string `json:"code"`
}

type providerView struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

func providers(ctx context.Context) ([]providerView, error) {
	if err := access.Require(ctx, read); err != nil {
		return nil, err
	}
	known, err := module.Contributions(ctx, providerPoint)
	shown := make([]providerView, len(known))
	for index := range known {
		shown[index] = providerView{known[index].Name, cmp.Or(known[index].Title, known[index].Name)}
	}
	return shown, err
}

func providerFailed(message string) error {
	return fault.New(fault.Unavailable, codeProviderFailed, message)
}

func chosenProvider(ctx context.Context, wanted *string) (*module.Contribution, error) {
	known, err := module.Contributions(ctx, providerPoint)
	if err != nil {
		return nil, err
	}
	place := slices.IndexFunc(known, func(one module.Contribution) bool { return wanted == nil || one.Name == *wanted })
	if place < 0 {
		return nil, fault.New(fault.Unavailable, codeNoProvider, "nenhum plugin de cobrança (boleto ou Pix) instalado")
	}
	return &known[place], nil
}

func loaded(ctx context.Context, kind, id string) (record.Values, error) {
	entity, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	return records.Load(ctx, entity, id)
}

func payer(ctx context.Context, charged record.Values) (any, error) {
	id, given := charged["company_id"].(string)
	if !given {
		return nil, nil
	}
	company, err := loaded(ctx, crm.Company, id)
	if err != nil || company == nil {
		return nil, err
	}
	return map[string]any{"name": company[nameField], "tax_id": company["tax_id"], "email": company["email"]}, nil
}

func ask(ctx context.Context, written string, wanted *string) (*charge, error) {
	id, err := identified(written)
	if err != nil {
		return nil, err
	}
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	charged, err := loaded(ctx, entryType, id)
	if err != nil {
		return nil, err
	}
	if charged == nil {
		return nil, entryMissing()
	}
	if status := charged["status"]; charged["direction"] != incoming || status == paid || status == cancelled {
		return nil, fault.New(fault.Conflict, codeEntryClosed, "só é possível cobrar lançamentos a receber em aberto")
	}
	provider, err := chosenProvider(ctx, wanted)
	if err != nil {
		return nil, err
	}
	paying, err := payer(ctx, charged)
	if err != nil {
		return nil, err
	}
	answer, err := provider.Call(ctx, map[string]any{
		"op": "create_charge", "entry_id": id, "description": charged[nameField], "amount": charged[amountField], "paid_amount": charged["paid_amount"],
		"due_on": charged["due_on"], "payer": paying,
	})
	if err != nil {
		return nil, providerFailed("o plugin de cobrança falhou: " + err.Error())
	}
	made, err := chargeFrom(answer)
	if err != nil {
		return nil, err
	}
	made.EntryID, made.Provider = id, provider.Name
	return made, made.save(ctx)
}

func told(value any) string {
	known, _ := value.(string)
	return known
}

func chargeFrom(answer json.RawMessage) (*charge, error) {
	var written map[string]any
	if json.Unmarshal(answer, &written) != nil {
		return nil, providerFailed("resposta inesperada do plugin de cobrança")
	}
	if refused := written["error"]; refused != nil {
		details, _ := refused.(map[string]any)
		return nil, providerFailed(cmp.Or(told(details["message"]), "o plugin de cobrança recusou"))
	}
	made := &charge{Reference: told(written["reference"])}
	if made.Reference == "" || len(made.Reference) > longestReference {
		return nil, providerFailed("resposta inesperada do plugin de cobrança")
	}
	if url := told(written["url"]); strings.HasPrefix(url, "https://") && len(url) <= longestURL {
		made.URL = &url
	}
	if code, given := written["code"].(string); given && len(code) <= longestCode {
		made.Code = &code
	}
	return made, nil
}

type reportedCharge map[string]any

func billingPlugin(ctx context.Context) (*module.Contribution, error) {
	if running := change.From(ctx).Execution; running != nil && running.ExecutorKind == change.PluginExecutor {
		known, err := module.Contributions(ctx, providerPoint)
		if err != nil {
			return nil, err
		}
		for index := range known {
			if known[index].Plugin == running.Executor {
				return &known[index], nil
			}
		}
	}
	return nil, fault.New(fault.Forbidden, "finance_charge_not_allowed", "only the plugin of a billing provider can report its payments")
}

func chargePaid(ctx context.Context, input reportedCharge) (*standing, error) {
	provider, err := billingPlugin(ctx)
	if err != nil {
		return nil, err
	}
	reference, given := input["reference"].(string)
	if !given {
		return nil, fault.New(fault.Validation, "", "reference is required")
	}
	entryID, err := entryByCharge(ctx, provider.Name, reference)
	if err != nil {
		return nil, err
	}
	amount, given := number(input["amount"])
	if !given {
		return nil, fault.New(fault.Validation, "", "amount is required")
	}
	return receive(access.With(ctx, access.System().ActingAs(access.PluginService, provider.Name)), entryID, input.receipt(provider.Name, reference, amount))
}

func (r reportedCharge) receipt(provider, reference string, amount float64) receipt {
	external := reference
	if event, given := r["event_id"].(string); given {
		external = event
	}
	received := receipt{amount: amount, method: otherMethod, notes: new("Pago via " + provider), externalID: new(text.Cut(external, longestExternal))}
	if method := told(r["method"]); slices.Contains(methods, method) {
		received.method = method
	}
	if written := told(r["paid_on"]); len(written) >= 10 {
		if day, valid := clock.ParseDay(written[:10]); valid {
			received.paidOn = &day
		}
	}
	return received
}

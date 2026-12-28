package enrichment

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/party"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"

	"github.com/google/uuid"
)

const (
	company = crm.Company

	lookupsPerMinute     = 60
	userLookupsPerMinute = 15
	mostItems            = 64
	validity             = time.Hour
	retention            = 24 * time.Hour

	codeCNPJMissing    = "enrichment_cnpj_missing"
	codeInvalidCNPJ    = "enrichment_invalid_cnpj"
	codeInvalidPostal  = "enrichment_invalid_postal_code"
	codeInvalidRequest = "enrichment_invalid_request"
	codeLookupMissing  = "enrichment_lookup_not_found"
	codeLookupExpired  = "enrichment_lookup_expired"
	codeNothing        = "enrichment_nothing_to_apply"
)

var postalItems = []string{"address_street", "address_complement", "address_district", "address_city", "address_city_code", "address_state", "address_postal_code"}

type proposed struct {
	Item       string  `json:"data_key"`
	Label      string  `json:"label"`
	Field      *string `json:"field_key"`
	FieldLabel *string `json:"field_label"`
	Current    any     `json:"current"`
	Proposed   string  `json:"proposed"`
	Changed    bool    `json:"changed"`
}

type lookupView struct {
	ID        string       `json:"id"`
	CompanyID string       `json:"company_id"`
	CNPJ      string       `json:"cnpj"`
	Source    string       `json:"source"`
	FetchedAt clock.Moment `json:"fetched_at"`
	Items     []proposed   `json:"items"`
}

type applied struct {
	CompanyID string   `json:"company_id"`
	Source    string   `json:"source"`
	CNPJ      string   `json:"cnpj"`
	Fields    []string `json:"fields"`
}

type lookupRequest struct {
	CompanyID string  `json:"company_id"`
	CNPJ      *string `json:"cnpj"`
}

type applyRequest struct {
	Items     []string `json:"items"`
	OnlyBlank bool     `json:"only_blank,default"`
}

func coded(code, message, field, problem string) error {
	failure := fault.Field(message, field, problem)
	failure.Code = code
	return failure
}

func companyMissing() error {
	return fault.New(fault.NotFound, "company_not_found", "empresa não encontrada")
}

func lookupMissing() error {
	return fault.New(fault.NotFound, codeLookupMissing, "consulta não encontrada")
}

func actor(ctx context.Context) string {
	if known := records.Creator(ctx); known != nil {
		return *known
	}
	return uuid.Nil.String()
}

func loadCompany(ctx context.Context, id string) (record.Values, error) {
	entity, enabled, err := module.EnabledEntity(ctx, company)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, companyMissing()
	}
	found, err := records.Load(ctx, entity, id)
	if kind := fault.From(err); err != nil && kind.Kind != fault.NotFound && kind.Kind != fault.Forbidden {
		return nil, err
	}
	if err != nil || found == nil {
		return nil, companyMissing()
	}
	return found, nil
}

func normalized(written string) (string, error) {
	digits, valid := field.Mask(party.CNPJ).Normalize(written)
	if !valid {
		return "", coded(codeInvalidCNPJ, "CNPJ inválido", "cnpj", "CNPJ inválido")
	}
	return digits, nil
}

func checkLimits(ctx context.Context) error {
	for _, known := range []struct {
		key  string
		most int
	}{{"lookup", lookupsPerMinute}, {"lookup_user:" + actor(ctx), userLookupsPerMinute}} {
		allowed, err := withinLimit(ctx, known.key, known.most)
		if err != nil {
			return err
		}
		if !allowed {
			return fault.New(fault.RateLimited, fault.CodeRateLimited, "muitas consultas em sequência; aguarde um minuto e tente novamente")
		}
	}
	return nil
}

func ask(ctx context.Context, identifier, value string) (*fetched, error) {
	if err := checkLimits(ctx); err != nil {
		return nil, err
	}
	return fetch(ctx, identifier, value)
}

func lookUp(ctx context.Context, id string, typed *string) (*lookupView, error) {
	if err := requireCompanies(ctx); err != nil {
		return nil, err
	}
	known, err := loadCompany(ctx, id)
	if err != nil {
		return nil, err
	}
	chosen, err := module.SettingsOf(ctx, moduleKey)
	if err != nil {
		return nil, err
	}
	written, _ := currentValue(known, cnpjField).(string)
	if typed != nil && strings.TrimSpace(*typed) != "" {
		written = *typed
	}
	if strings.TrimSpace(written) == "" {
		return nil, coded(codeCNPJMissing, "informe o CNPJ da empresa", "cnpj", "informe o CNPJ")
	}
	digits, err := normalized(strings.TrimSpace(written))
	if err != nil {
		return nil, err
	}
	found, err := ask(ctx, byCNPJ, digits)
	if err != nil {
		return nil, err
	}
	if address := fullAddress(found.Data); address != "" {
		found.Data[addressItem] = address
	}
	found.Data[cnpjItem] = formatCNPJ(digits)
	now := clock.Now()
	lookup := &stored{ID: clock.NewID(), CompanyID: id, CNPJ: digits, Source: found.Source, FetchedAt: clock.Moment{Time: now}}
	lookup.Data.Value = found.Data
	if err := keep(ctx, lookup, actor(ctx), now.Add(-retention)); err != nil {
		return nil, err
	}
	items, err := proposal(ctx, chosen, known, found.Data)
	return &lookupView{lookup.ID, id, found.Data[cnpjItem], lookup.Source, lookup.FetchedAt, items}, err
}

func requireCompanies(ctx context.Context) error {
	if err := access.Require(ctx, usage); err != nil {
		return err
	}
	return access.Require(ctx, crm.ReadCompanies)
}

func companyFields(ctx context.Context) (*fields.Set, error) {
	entity, _, err := module.EnabledEntity(ctx, company)
	if err != nil {
		return nil, err
	}
	return fields.Visible(ctx, entity)
}

func proposal(ctx context.Context, chosen module.Settings, known record.Values, data map[string]string) ([]proposed, error) {
	set, err := companyFields(ctx)
	if err != nil {
		return nil, err
	}
	items := []proposed{}
	for _, mapped := range targets(chosen) {
		value, given := data[mapped.item]
		if !given {
			continue
		}
		item := proposed{Item: mapped.item, Label: mapped.label, Proposed: value}
		if target := set.Active(mapped.field); target != nil {
			item.Field, item.FieldLabel, item.Current = &target.Key, &target.Label, currentValue(known, target.Key)
			item.Changed = !same(item.Current, value)
		}
		items = append(items, item)
	}
	return items, nil
}

func same(current any, value string) bool {
	written, isText := current.(string)
	return isText && strings.TrimSpace(written) == strings.TrimSpace(value)
}

func (r *applyRequest) check() error {
	if len(r.Items) > mostItems {
		return fault.New(fault.Validation, codeInvalidRequest, "too many items")
	}
	return nil
}

func apply(ctx context.Context, written string, request *applyRequest) (*applied, error) {
	if err := access.Require(ctx, usage); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, lookupMissing()
	}
	lookup, err := findLookup(ctx, id)
	if err != nil {
		return nil, err
	}
	if lookup == nil {
		return nil, lookupMissing()
	}
	if clock.Now().Sub(lookup.FetchedAt.Time) > validity {
		return nil, fault.New(fault.Validation, codeLookupExpired, "a consulta expirou; consulte o CNPJ novamente")
	}
	known, err := loadCompany(ctx, lookup.CompanyID)
	if err != nil {
		return nil, err
	}
	chosen, err := module.SettingsOf(ctx, moduleKey)
	if err != nil {
		return nil, err
	}
	set, err := companyFields(ctx)
	if err != nil {
		return nil, err
	}
	wanted := selected(targets(chosen), set, known, lookup.Data.Value, request)
	if len(wanted) == 0 {
		return nil, fault.New(fault.Validation, codeNothing, "nenhum campo para preencher: escolha dados com campo mapeado e valor diferente do atual")
	}
	if err := fill(ctx, set, lookup, known, wanted); err != nil {
		return nil, err
	}
	view := &applied{CompanyID: lookup.CompanyID, Source: lookup.Source, CNPJ: formatCNPJ(lookup.CNPJ), Fields: make([]string, len(wanted))}
	for index, one := range wanted {
		view.Fields[index] = one.field
	}
	return view, nil
}

func selected(mapped []target, set *fields.Set, known record.Values, data map[string]string, request *applyRequest) []filled {
	var wanted []filled
	for _, key := range request.Items {
		place := slices.IndexFunc(mapped, func(one target) bool { return one.item == key })
		if place < 0 {
			continue
		}
		goal := mapped[place]
		value, given := data[key]
		if !given || set.Active(goal.field) == nil || slices.ContainsFunc(wanted, func(one filled) bool { return one.field == goal.field }) {
			continue
		}
		current := currentValue(known, goal.field)
		if !same(current, value) && (!request.OnlyBlank || blank(current)) {
			wanted = append(wanted, filled{key, goal.field, value})
		}
	}
	return wanted
}

func blank(value any) bool {
	written, isText := value.(string)
	return value == nil || isText && strings.TrimSpace(written) == ""
}

func fill(ctx context.Context, set *fields.Set, lookup *stored, known record.Values, wanted []filled) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	input, changes, names := &records.Input{Values: record.Values{}, Custom: record.Values{}}, []change.Field{}, []string{}
	for _, one := range wanted {
		if set.Find(one.field).System != nil {
			input.Values[one.field] = one.value
		} else {
			input.Custom[one.field] = one.value
		}
		changes, names = append(changes, change.Field{Field: one.field, Old: currentValue(known, one.field), New: one.value}), append(names, one.field)
	}
	entity, _, err := module.EnabledEntity(ctx, company)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := records.ChangeIn(ctx, tx, entity, lookup.CompanyID, input); err != nil {
			return err
		}
		if err := rememberSources(ctx, tx, lookup, wanted, actor(ctx), clock.Now()); err != nil {
			return err
		}
		mutation := change.Mutation{Record: &change.Ref{Type: company, ID: lookup.CompanyID}, Type: eventEnriched, Payload: map[string]any{
			"company_id": lookup.CompanyID, "cnpj": formatCNPJ(lookup.CNPJ), "source": lookup.Source, "fetched_at": clock.Offset(lookup.FetchedAt.Time),
			"fields": names, "changes": changes,
		}}
		if err := change.Publish(ctx, tx, mutation); err != nil {
			return err
		}
		mutation.Changes = append(changes, change.Field{Field: "enrichment_source", New: lookup.Source})
		return change.Audit(ctx, tx, mutation)
	})
}

type companyData struct {
	CNPJ   string            `json:"cnpj"`
	Source string            `json:"source"`
	Data   map[string]string `json:"data"`
}

func dataOf(ctx context.Context, written string) (*companyData, error) {
	if err := access.Require(ctx, usage); err != nil {
		return nil, err
	}
	digits, err := normalized(written)
	if err != nil {
		return nil, err
	}
	found, err := ask(ctx, byCNPJ, digits)
	if err != nil {
		return nil, err
	}
	return &companyData{digits, found.Source, found.Data}, nil
}

type postalAddress struct {
	PostalCode string            `json:"postal_code"`
	Source     string            `json:"source"`
	Address    map[string]string `json:"address"`
}

func addressAt(ctx context.Context, written string) (*postalAddress, error) {
	if err := access.Require(ctx, usage); err != nil {
		return nil, err
	}
	digits := strings.Map(func(letter rune) rune {
		if letter < '0' || letter > '9' {
			return -1
		}
		return letter
	}, written)
	if len(digits) != 8 || strings.Trim(digits, "0") == "" {
		return nil, coded(codeInvalidPostal, "CEP inválido", "postal_code", "informe os 8 dígitos do CEP")
	}
	found, err := ask(ctx, byPostalCode, digits)
	if err != nil {
		return nil, err
	}
	address := &postalAddress{digits[:5] + "-" + digits[5:], found.Source, map[string]string{}}
	for _, key := range postalItems {
		if value, given := found.Data[key]; given {
			address.Address[key] = value
		}
	}
	address.Address["address_postal_code"] = address.PostalCode
	return address, nil
}

type overview struct {
	CompanyID string        `json:"company_id"`
	CNPJ      *string       `json:"cnpj"`
	Installed bool          `json:"source_installed"`
	Automatic bool          `json:"automatic"`
	Sources   []fieldSource `json:"sources"`
}

func overviewOf(ctx context.Context, written string) (*overview, error) {
	if err := requireCompanies(ctx); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, companyMissing()
	}
	known, err := loadCompany(ctx, id)
	if err != nil {
		return nil, err
	}
	chosen, err := module.SettingsOf(ctx, moduleKey)
	if err != nil {
		return nil, err
	}
	view := &overview{CompanyID: id, Automatic: chosen.Flag(automatic)}
	if digits, held := known[cnpjField].(string); held {
		view.CNPJ = new(formatCNPJ(digits))
	}
	found, err := fieldSources(ctx, id)
	if err != nil {
		return nil, err
	}
	view.Sources = append([]fieldSource{}, found...)
	installed, err := sourcesOf(ctx, byCNPJ)
	view.Installed = len(installed) > 0
	return view, err
}
